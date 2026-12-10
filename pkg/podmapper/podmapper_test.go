/*
 * Copyright 2026 Zhejiang Runhe Cloud Intelligence Technology Co., Ltd.
 * SPDX-License-Identifier: Apache-2.0
 */

package podmapper

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	podresourcesapi "k8s.io/kubelet/pkg/apis/podresources/v1"

	"github.com/flytiger-eco/device-exporter-for-sail/pkg/types"
)

type fakeLister struct {
	resp *podresourcesapi.ListPodResourcesResponse
	err  error
}

func (f *fakeLister) List(context.Context) (*podresourcesapi.ListPodResourcesResponse, error) {
	return f.resp, f.err
}

type fakeUID struct{}

func (fakeUID) PodUID(_ context.Context, ns, name string) (string, bool) {
	return "uid-" + ns + "/" + name, true
}

func resp(pods ...*podresourcesapi.PodResources) *podresourcesapi.ListPodResourcesResponse {
	return &podresourcesapi.ListPodResourcesResponse{PodResources: pods}
}

func pod(ns, name, container, resource string, ids ...string) *podresourcesapi.PodResources {
	return &podresourcesapi.PodResources{
		Namespace: ns,
		Name:      name,
		Containers: []*podresourcesapi.ContainerResources{
			{Name: container, Devices: []*podresourcesapi.ContainerDevices{
				{ResourceName: resource, DeviceIds: ids},
			}},
		},
	}
}

var devices = []types.Device{
	{Index: 0, UUID: "GPU-0"},
	{Index: 1, UUID: "GPU-1"},
}

func TestMapUUID(t *testing.T) {
	l := &fakeLister{resp: resp(pod("ns", "p1", "c1", DefaultResourceName, "GPU-0"))}
	m := newWithLister(l, DefaultResourceName, nil)
	got, err := m.Map(context.Background(), devices)
	require.NoError(t, err)
	require.Len(t, got["GPU-0"], 1)
	assert.Equal(t, types.Pod{Namespace: "ns", Name: "p1", Container: "c1"}, got["GPU-0"][0])
}

func TestMapNumericIndex(t *testing.T) {
	l := &fakeLister{resp: resp(pod("ns", "p1", "c1", DefaultResourceName, "1"))}
	m := newWithLister(l, DefaultResourceName, nil)
	got, err := m.Map(context.Background(), devices)
	require.NoError(t, err)
	require.Len(t, got["GPU-1"], 1)
	assert.Equal(t, "p1", got["GPU-1"][0].Name)
}

func TestMapResourceFilter(t *testing.T) {
	l := &fakeLister{resp: resp(
		pod("ns", "p1", "c1", "other.com/gpu", "GPU-0"),
		pod("ns", "p2", "c2", DefaultResourceName, "GPU-1"),
	)}
	m := newWithLister(l, DefaultResourceName, nil)
	got, err := m.Map(context.Background(), devices)
	require.NoError(t, err)
	assert.Empty(t, got["GPU-0"])
	require.Len(t, got["GPU-1"], 1)
}

func TestMapDedup(t *testing.T) {
	// One allocation reports the same device twice; it must collapse to one pod.
	l := &fakeLister{resp: resp(pod("ns", "p1", "c1", DefaultResourceName, "GPU-0", "GPU-0"))}
	m := newWithLister(l, DefaultResourceName, nil)
	got, err := m.Map(context.Background(), devices)
	require.NoError(t, err)
	assert.Len(t, got["GPU-0"], 1)
}

func TestMapSharedDevice(t *testing.T) {
	l := &fakeLister{resp: resp(
		pod("ns", "p1", "c1", DefaultResourceName, "GPU-0"),
		pod("ns", "p2", "c2", DefaultResourceName, "GPU-0"),
	)}
	m := newWithLister(l, DefaultResourceName, nil)
	got, err := m.Map(context.Background(), devices)
	require.NoError(t, err)
	assert.Len(t, got["GPU-0"], 2)
}

func TestMapUIDResolver(t *testing.T) {
	l := &fakeLister{resp: resp(pod("ns", "p1", "c1", DefaultResourceName, "GPU-0"))}
	m := newWithLister(l, DefaultResourceName, fakeUID{})
	got, err := m.Map(context.Background(), devices)
	require.NoError(t, err)
	assert.Equal(t, "uid-ns/p1", got["GPU-0"][0].UID)
}

func TestMapRawMIGKey(t *testing.T) {
	l := &fakeLister{resp: resp(pod("ns", "p1", "c1", DefaultResourceName, "MIG-abc"))}
	m := newWithLister(l, DefaultResourceName, nil)
	got, err := m.Map(context.Background(), devices)
	require.NoError(t, err)
	require.Len(t, got["MIG-abc"], 1)
}

func TestMapListError(t *testing.T) {
	m := newWithLister(&fakeLister{err: errors.New("boom")}, DefaultResourceName, nil)
	_, err := m.Map(context.Background(), devices)
	require.Error(t, err)
}

func TestEnrich(t *testing.T) {
	mapping := map[string][]types.Pod{
		"GPU-0": {{Namespace: "ns", Name: "p1", Container: "c1", UID: "u1"}},
		"GPU-1": {{Namespace: "ns", Name: "p2", Container: "c2"}, {Namespace: "ns", Name: "p3", Container: "c3"}},
	}
	metrics := []types.Metric{
		{Name: "m", Labels: map[string]string{"device": "GPU-0"}},
		{Name: "m", Labels: map[string]string{"device": "GPU-1"}},
		{Name: "m", Labels: map[string]string{"device": "GPU-9"}},                  // unmapped
		{Name: "m", Labels: map[string]string{"device": "GPU-0", "pod": "preset"}}, // already stamped
	}
	out := Enrich(metrics, mapping)
	// GPU-0 -> 1, GPU-1 -> 2 (fan-out), GPU-9 -> 1, preset -> 1 = 5
	require.Len(t, out, 5)
	assert.Equal(t, "p1", out[0].Labels["pod"])
	assert.Equal(t, "u1", out[0].Labels["uid"])
	assert.Equal(t, "ns", out[0].Labels["namespace"])
	assert.Equal(t, "p2", out[1].Labels["pod"])
	assert.Equal(t, "p3", out[2].Labels["pod"])
	assert.Empty(t, out[3].Labels["pod"])
	assert.Equal(t, "preset", out[4].Labels["pod"])
}

// TestEnrichUIDNoLeak verifies a pod without a UID does not inherit the UID of
// another pod sharing the device, and that Enrich does not mutate its input.
func TestEnrichUIDNoLeak(t *testing.T) {
	mapping := map[string][]types.Pod{
		"GPU-0": {
			{Namespace: "ns", Name: "p1", Container: "c1", UID: "uid-1"},
			{Namespace: "ns", Name: "p2", Container: "c2"}, // no UID
		},
	}
	input := []types.Metric{{Name: "m", Labels: map[string]string{"device": "GPU-0"}}}
	out := Enrich(input, mapping)
	require.Len(t, out, 2)
	assert.Equal(t, "uid-1", out[0].Labels["uid"])
	_, leaked := out[1].Labels["uid"]
	assert.False(t, leaked, "pod without UID must not inherit another pod's UID")
	// Input must not be mutated.
	_, inputStamped := input[0].Labels["pod"]
	assert.False(t, inputStamped, "Enrich must not mutate its input")
}

// TestMapDuplicateIndex is a regression test: two devices sharing an index
// must not make a numeric pod-resources ID resolve last-writer-wins to the
// wrong device. The first occurrence is kept and the duplicate skipped.
func TestMapDuplicateIndex(t *testing.T) {
	dup := []types.Device{{Index: 0, UUID: "GPU-A"}, {Index: 0, UUID: "GPU-B"}}
	l := &fakeLister{resp: resp(pod("ns", "p1", "c1", DefaultResourceName, "0"))}
	m := newWithLister(l, DefaultResourceName, nil)
	got, err := m.Map(context.Background(), dup)
	require.NoError(t, err)
	require.Len(t, got["GPU-A"], 1, "numeric ID must resolve to the first device, not the duplicate")
	assert.Empty(t, got["GPU-B"], "duplicate index must be skipped")
}

// TestMapDuplicateUUID verifies a repeated UUID does not register a second
// index under the same UUID (which would mis-attribute a numeric ID).
func TestMapDuplicateUUID(t *testing.T) {
	dup := []types.Device{{Index: 0, UUID: "GPU-A"}, {Index: 1, UUID: "GPU-A"}}
	l := &fakeLister{resp: resp(pod("ns", "p1", "c1", DefaultResourceName, "1"))}
	m := newWithLister(l, DefaultResourceName, nil)
	got, err := m.Map(context.Background(), dup)
	require.NoError(t, err)
	// Index 1 was skipped (duplicate UUID), so its numeric ID must not resolve.
	assert.Empty(t, got["GPU-A"])
	require.Len(t, got["1"], 1, "ambiguous numeric ID is kept verbatim, not mis-attributed")
}

// TestMapEmptyUUID verifies a device without a UUID is skipped defensively even
// if the collector hands one over.
func TestMapEmptyUUID(t *testing.T) {
	devs := []types.Device{{Index: 0, UUID: ""}, {Index: 1, UUID: "GPU-1"}}
	l := &fakeLister{resp: resp(
		pod("ns", "p1", "c1", DefaultResourceName, "0"),
		pod("ns", "p2", "c2", DefaultResourceName, "1"),
	)}
	m := newWithLister(l, DefaultResourceName, nil)
	got, err := m.Map(context.Background(), devs)
	require.NoError(t, err)
	require.Len(t, got["GPU-1"], 1)
	assert.Empty(t, got[""], "empty-UUID device must not be attributed")
	require.Len(t, got["0"], 1, "numeric ID of an unidentified device is kept verbatim")
}
