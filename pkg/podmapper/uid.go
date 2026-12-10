/*
 * Copyright 2026 Zhejiang Runhe Cloud Intelligence Technology Co., Ltd.
 * SPDX-License-Identifier: Apache-2.0
 */

package podmapper

import (
	"context"
	"sync"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/rest"
)

const (
	// defaultUIDTTL bounds how long a resolved UID is reused before it is
	// revalidated against the API server. It is kept short (on the order of a
	// scrape interval) so a pod recreated under the same namespace/name is
	// re-resolved promptly instead of serving the dead pod's UID for minutes.
	defaultUIDTTL = 30 * time.Second
	// uidGetTimeout bounds a single API-server GET when the caller's context
	// carries no earlier deadline.
	uidGetTimeout = 5 * time.Second
	// maxUIDCacheEntries caps the cache so a burst of distinct live pods cannot
	// grow it without limit. Expired entries are evicted lazily on access.
	maxUIDCacheEntries = 1024
)

// KubeUIDResolver resolves pod UIDs from the Kubernetes API server. The
// kubelet pod-resources API reports namespace/name but not UID, so attribution
// uses this resolver to fill the uid label. It requires in-cluster config and
// RBAC permitting pods get.
//
// API-server load is kept minimal: it issues targeted GETs only for the pods
// that hold devices on this node (never list/watch of all pods), coalesces
// concurrent lookups of the same pod into a single GET, and caches each
// resolved UID for a short TTL so a pod is fetched at most once per TTL window.
type KubeUIDResolver struct {
	client   kubernetes.Interface
	mu       sync.Mutex
	cache    map[string]uidEntry
	inflight map[string]*uidCall
	ttl      time.Duration
}

type uidEntry struct {
	uid    string
	expiry time.Time
}

// uidCall is one in-flight GET shared by every concurrent lookup of a key
// (single-flight), so a slow stale GET can never race a newer one into the
// cache for the same pod.
type uidCall struct {
	done chan struct{}
	uid  string
	ok   bool
}

// NewKubeUIDResolver builds a resolver from the in-cluster service account.
func NewKubeUIDResolver() (*KubeUIDResolver, error) {
	cfg, err := rest.InClusterConfig()
	if err != nil {
		return nil, err
	}
	cs, err := kubernetes.NewForConfig(cfg)
	if err != nil {
		return nil, err
	}
	return &KubeUIDResolver{
		client:   cs,
		cache:    make(map[string]uidEntry),
		inflight: make(map[string]*uidCall),
		ttl:      defaultUIDTTL,
	}, nil
}

// PodUID returns the UID of the named pod, or false when it cannot be resolved.
// The scrape context is honored end to end: a canceled scrape aborts the GET
// (and any wait on an in-flight lookup) instead of running to completion.
// Resolved UIDs are cached for the TTL to avoid repeated API-server GETs.
func (r *KubeUIDResolver) PodUID(ctx context.Context, namespace, name string) (string, bool) {
	if ctx.Err() != nil {
		return "", false
	}
	key := namespace + "/" + name
	r.mu.Lock()
	r.evictExpiredLocked()
	if e, ok := r.cache[key]; ok && time.Now().Before(e.expiry) {
		r.mu.Unlock()
		return e.uid, true
	}
	// Another goroutine is already fetching this key: wait on its result rather
	// than issuing a second GET that could overwrite a newer UID.
	if c, ok := r.inflight[key]; ok {
		r.mu.Unlock()
		select {
		case <-c.done:
			return c.uid, c.ok
		case <-ctx.Done():
			return "", false
		}
	}
	c := &uidCall{done: make(chan struct{})}
	if r.inflight == nil {
		r.inflight = make(map[string]*uidCall)
	}
	r.inflight[key] = c
	r.mu.Unlock()

	uid, ok := r.fetch(ctx, namespace, name)

	r.mu.Lock()
	c.uid, c.ok = uid, ok
	delete(r.inflight, key)
	if ok {
		r.cache[key] = uidEntry{uid: uid, expiry: time.Now().Add(r.ttl)}
		r.trimLocked(key)
	} else {
		// Never keep a stale entry alive after a failed revalidation.
		delete(r.cache, key)
	}
	close(c.done)
	r.mu.Unlock()
	return uid, ok
}

// fetch performs one bounded API-server GET under the caller's context.
func (r *KubeUIDResolver) fetch(ctx context.Context, namespace, name string) (string, bool) {
	if ctx.Err() != nil {
		return "", false
	}
	cctx, cancel := context.WithTimeout(ctx, uidGetTimeout)
	defer cancel()
	pod, err := r.client.CoreV1().Pods(namespace).Get(cctx, name, metav1.GetOptions{})
	if err != nil || pod == nil {
		return "", false
	}
	return string(pod.UID), true
}

// evictExpiredLocked drops expired entries so the cache cannot grow through
// pods that come and go. Callers hold r.mu.
func (r *KubeUIDResolver) evictExpiredLocked() {
	now := time.Now()
	for k, e := range r.cache {
		if !now.Before(e.expiry) {
			delete(r.cache, k)
		}
	}
}

// trimLocked enforces the size cap after an insert, keeping the just-resolved
// key. Callers hold r.mu.
func (r *KubeUIDResolver) trimLocked(keep string) {
	if len(r.cache) <= maxUIDCacheEntries {
		return
	}
	for k := range r.cache {
		if len(r.cache) <= maxUIDCacheEntries {
			break
		}
		if k != keep {
			delete(r.cache, k)
		}
	}
}
