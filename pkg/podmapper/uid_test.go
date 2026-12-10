/*
 * Copyright 2026 Zhejiang Runhe Cloud Intelligence Technology Co., Ltd.
 * SPDX-License-Identifier: Apache-2.0
 */

package podmapper

import (
	"context"
	"fmt"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/client-go/kubernetes/fake"
	k8stesting "k8s.io/client-go/testing"
)

func newTestResolver(client *fake.Clientset, ttl time.Duration) *KubeUIDResolver {
	return &KubeUIDResolver{
		client:   client,
		cache:    make(map[string]uidEntry),
		inflight: make(map[string]*uidCall),
		ttl:      ttl,
	}
}

func uidPod(ns, name, uid string) *corev1.Pod {
	return &corev1.Pod{ObjectMeta: metav1.ObjectMeta{Namespace: ns, Name: name, UID: types.UID(uid)}}
}

// TestKubeUIDResolverCaches verifies a pod UID is fetched once and cached, so
// repeated scrapes do not issue repeated API-server GETs.
func TestKubeUIDResolverCaches(t *testing.T) {
	client := fake.NewSimpleClientset(uidPod("ns", "p1", "uid-1"))
	r := newTestResolver(client, time.Minute)

	for i := 0; i < 6; i++ {
		uid, ok := r.PodUID(context.Background(), "ns", "p1")
		require.True(t, ok)
		assert.Equal(t, "uid-1", uid)
	}

	gets := 0
	for _, a := range client.Actions() {
		if a.GetVerb() == "get" && a.GetResource().Resource == "pods" {
			gets++
		}
	}
	assert.Equal(t, 1, gets, "UID must be fetched once and cached across calls")
}

// TestKubeUIDResolverMissing verifies a missing pod returns false (no uid).
func TestKubeUIDResolverMissing(t *testing.T) {
	client := fake.NewSimpleClientset()
	r := newTestResolver(client, time.Minute)
	_, ok := r.PodUID(context.Background(), "ns", "absent")
	assert.False(t, ok)
}

// TestKubeUIDResolverRecreation is a regression test: a pod recreated under
// the same namespace/name with a new UID must resolve to the new UID once the
// short TTL elapses, never the dead pod's cached UID. The entry is expired
// deterministically to simulate the production TTL window passing.
func TestKubeUIDResolverRecreation(t *testing.T) {
	client := fake.NewSimpleClientset(uidPod("ns", "p1", "uid-1"))
	r := newTestResolver(client, time.Minute)

	uid, ok := r.PodUID(context.Background(), "ns", "p1")
	require.True(t, ok)
	require.Equal(t, "uid-1", uid)

	// Recreate the pod: same namespace/name, new UID.
	_, err := client.CoreV1().Pods("ns").Update(context.Background(), uidPod("ns", "p1", "uid-2"), metav1.UpdateOptions{})
	require.NoError(t, err)

	// Simulate the short TTL elapsing (production revalidates on this window).
	r.mu.Lock()
	r.cache["ns/p1"] = uidEntry{uid: "uid-1", expiry: time.Now().Add(-time.Second)}
	r.mu.Unlock()

	uid, ok = r.PodUID(context.Background(), "ns", "p1")
	require.True(t, ok)
	assert.Equal(t, "uid-2", uid, "recreated pod must resolve to its new UID, not the stale cached one")
}

// TestDefaultUIDTTLIsShort guards the fix: the production TTL must stay
// short so recreation is re-resolved promptly (it was previously 10 minutes).
func TestDefaultUIDTTLIsShort(t *testing.T) {
	assert.LessOrEqual(t, defaultUIDTTL, time.Minute,
		"UID cache TTL must be short so a recreated pod is re-resolved promptly")
}

// TestKubeUIDResolverEvictsExpired is a regression test: expired entries are
// evicted lazily on access instead of accumulating forever.
func TestKubeUIDResolverEvictsExpired(t *testing.T) {
	client := fake.NewSimpleClientset(uidPod("ns", "p1", "uid-1"))
	r := newTestResolver(client, time.Minute)
	r.cache["ns/gone"] = uidEntry{uid: "old", expiry: time.Now().Add(-time.Hour)}

	_, ok := r.PodUID(context.Background(), "ns", "p1")
	require.True(t, ok)

	r.mu.Lock()
	_, exists := r.cache["ns/gone"]
	r.mu.Unlock()
	assert.False(t, exists, "expired entry must be evicted on access")
}

// TestKubeUIDResolverBoundedCache is a regression test: the cache is capped
// even under a burst of distinct live pods.
func TestKubeUIDResolverBoundedCache(t *testing.T) {
	client := fake.NewSimpleClientset()
	client.PrependReactor("get", "pods", func(action k8stesting.Action) (bool, runtime.Object, error) {
		ga := action.(k8stesting.GetAction)
		return true, uidPod(ga.GetNamespace(), ga.GetName(), "uid-"+ga.GetName()), nil
	})
	r := newTestResolver(client, time.Minute)

	for i := 0; i < maxUIDCacheEntries+10; i++ {
		_, ok := r.PodUID(context.Background(), "ns", fmt.Sprintf("p%d", i))
		require.True(t, ok)
	}

	r.mu.Lock()
	n := len(r.cache)
	r.mu.Unlock()
	assert.LessOrEqual(t, n, maxUIDCacheEntries, "cache must be bounded")
}

// TestKubeUIDResolverHonorsContext is a regression test: a canceled scrape
// context aborts resolution instead of issuing/completing a background GET.
func TestKubeUIDResolverHonorsContext(t *testing.T) {
	client := fake.NewSimpleClientset(uidPod("ns", "p1", "uid-1"))
	r := newTestResolver(client, time.Minute)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, ok := r.PodUID(ctx, "ns", "p1")
	assert.False(t, ok, "canceled context must abort UID resolution")
}

// TestKubeUIDResolverConcurrentStaleWrite is a regression test: concurrent
// lookups of one key coalesce into a single GET (single-flight), so a slow
// stale GET can never overwrite a newer UID for the same pod.
func TestKubeUIDResolverConcurrentStaleWrite(t *testing.T) {
	var gets int32
	release := make(chan struct{})
	client := fake.NewSimpleClientset()
	client.PrependReactor("get", "pods", func(_ k8stesting.Action) (bool, runtime.Object, error) {
		atomic.AddInt32(&gets, 1)
		<-release // hold the GET open so concurrent lookups pile up
		return true, uidPod("ns", "p1", "uid-1"), nil
	})
	r := newTestResolver(client, time.Minute)

	const n = 8
	var wg sync.WaitGroup
	uids := make([]string, n)
	oks := make([]bool, n)
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			uids[i], oks[i] = r.PodUID(context.Background(), "ns", "p1")
		}(i)
	}
	// Let every goroutine arrive and coalesce on the single in-flight GET.
	time.Sleep(30 * time.Millisecond)
	close(release)
	wg.Wait()

	assert.Equal(t, int32(1), atomic.LoadInt32(&gets),
		"concurrent resolves for one key must coalesce into a single GET (no concurrent stale writes)")
	for i := 0; i < n; i++ {
		require.True(t, oks[i])
		assert.Equal(t, "uid-1", uids[i])
	}
}
