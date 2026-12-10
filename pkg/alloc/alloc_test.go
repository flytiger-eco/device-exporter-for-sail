/*
 * Copyright 2026 Zhejiang Runhe Cloud Intelligence Technology Co., Ltd.
 * SPDX-License-Identifier: Apache-2.0
 */

package alloc

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/flytiger-eco/device-exporter-for-sail/pkg/types"
)

func devices() []types.Device {
	return []types.Device{
		{Index: 0, UUID: "GPU-0", Name: "ZW-M890L", Minor: 0},
		{Index: 1, UUID: "GPU-1", Name: "ZW-M890L", Minor: -1},
	}
}

func byName(metrics []types.Metric) map[string]types.Metric {
	out := map[string]types.Metric{}
	for _, m := range metrics {
		out[m.Name] = m
	}
	return out
}

func TestCollectValid(t *testing.T) {
	c := New("node-1")
	mapping := map[string][]types.Pod{
		"GPU-0": {{Namespace: "ns", Name: "p1", Container: "c1"}},
	}
	metrics := c.Collect(devices(), mapping, true)
	// validity + 2 per-device + count = 4
	require.Len(t, metrics, 4)
	m := byName(metrics)
	assert.Equal(t, 1.0, m["sail_allocation_valid"].Value)
	assert.Equal(t, 1.0, m["sail_allocated_devices"].Value)
	assert.Equal(t, "node-1", m["sail_allocation_valid"].Labels["hostname"])

	perDevice := map[string]types.Metric{}
	for _, mm := range metrics {
		if mm.Name == "sail_device_allocated" {
			perDevice[mm.Labels["device"]] = mm
		}
	}
	assert.Equal(t, 1.0, perDevice["GPU-0"].Value)
	assert.Equal(t, 0.0, perDevice["GPU-1"].Value)
	assert.Equal(t, "0", perDevice["GPU-0"].Labels["minor"])
	_, hasMinor := perDevice["GPU-1"].Labels["minor"]
	assert.False(t, hasMinor, "unknown minor omitted")
}

func TestCollectInvalidFailClosed(t *testing.T) {
	c := New("node-1")
	mapping := map[string][]types.Pod{"GPU-0": {{Name: "p1"}}}
	metrics := c.Collect(devices(), mapping, false)
	// Only the validity gauge; no allocation quantities leak.
	require.Len(t, metrics, 1)
	assert.Equal(t, "sail_allocation_valid", metrics[0].Name)
	assert.Equal(t, 0.0, metrics[0].Value)
}

func TestCollectNoAllocations(t *testing.T) {
	c := New("n")
	metrics := c.Collect(devices(), map[string][]types.Pod{}, true)
	m := byName(metrics)
	assert.Equal(t, 1.0, m["sail_allocation_valid"].Value)
	assert.Equal(t, 0.0, m["sail_allocated_devices"].Value)
}

func TestCollectEmptyDevices(t *testing.T) {
	c := New("n")
	metrics := c.Collect(nil, nil, true)
	// validity + count = 2
	require.Len(t, metrics, 2)
	assert.Equal(t, 0.0, byName(metrics)["sail_allocated_devices"].Value)
}
