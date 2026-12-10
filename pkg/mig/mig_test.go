/*
 * Copyright 2026 Zhejiang Runhe Cloud Intelligence Technology Co., Ltd.
 * SPDX-License-Identifier: Apache-2.0
 */

package mig

import (
	"errors"
	"testing"

	"github.com/flytiger-eco/go-hgml/pkg/hgml"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type fakeInstance struct {
	uuid    string
	sliceID uint
	profile string
	metrics hgml.Metrics
	err     error
}

func (f *fakeInstance) UUID() (string, error)  { return f.uuid, f.err }
func (f *fakeInstance) SliceID() (uint, error) { return f.sliceID, f.err }
func (f *fakeInstance) Describe() (hgml.DeviceInfo, error) {
	return hgml.DeviceInfo{Name: f.profile}, f.err
}
func (f *fakeInstance) Metrics() (hgml.Metrics, error) { return f.metrics, f.err }

type fakeParent struct {
	index     int
	model     string
	mode      hgml.MIGMode
	modeErr   error
	instances []migInstance
	migErr    error
}

func (f *fakeParent) Index() (int, error)                { return f.index, nil }
func (f *fakeParent) Describe() (hgml.DeviceInfo, error) { return hgml.DeviceInfo{Name: f.model}, nil }
func (f *fakeParent) MIGMode() (hgml.MIGMode, hgml.MIGMode, error) {
	return f.mode, f.mode, f.modeErr
}
func (f *fakeParent) MIGDevices() ([]migInstance, error) { return f.instances, f.migErr }

type fakeLibrary struct {
	devs   []parentDevice
	err    error
	closed bool
}

func (f *fakeLibrary) Devices() ([]parentDevice, error) { return f.devs, f.err }
func (f *fakeLibrary) Close() error                     { f.closed = true; return nil }

func sampleInstance() *fakeInstance {
	return &fakeInstance{
		uuid:    "MIG-abc",
		sliceID: 3,
		profile: "1g.5gb",
		metrics: hgml.Metrics{
			Usage:       hgml.Usage{Compute: 40, Memory: 20},
			Memory:      hgml.MemoryUsage{Used: 1024, Total: 4096, Free: 3072},
			PowerUsage:  75000,
			Temperature: 60,
			Clocks:      hgml.ClockSnapshot{SM: 1410, Memory: 1215},
			PCIe:        hgml.PCIeThroughput{Tx: 100, Rx: 200},
		},
	}
}

func migLibrary() *fakeLibrary {
	return &fakeLibrary{devs: []parentDevice{
		&fakeParent{index: 2, model: "ZW-M890L", mode: hgml.MIGEnabled, instances: []migInstance{sampleInstance()}},
	}}
}

func TestCollect(t *testing.T) {
	c := newWithLibrary(migLibrary(), "node-1")
	metrics, err := c.Collect()
	require.NoError(t, err)
	require.Len(t, metrics, 11)

	byName := map[string]float64{}
	for _, m := range metrics {
		byName[m.Name] = m.Value
		assert.Equal(t, "MIG-abc", m.Labels["device"])
		assert.Equal(t, "MIG-abc", m.Labels["mig_uuid"])
		assert.Equal(t, "1g.5gb", m.Labels["mig_profile"])
		assert.Equal(t, "3", m.Labels["gpu_instance_id"])
		assert.Equal(t, "ZW-M890L", m.Labels["modelName"])
		assert.Equal(t, "node-1", m.Labels["hostname"])
	}
	assert.InDelta(t, 40, byName["sail_device_utilization_percent"], 1e-9)
	assert.InDelta(t, 1024, byName["sail_device_memory_used_bytes"], 1e-9)
	assert.InDelta(t, 75, byName["sail_device_power_usage_watts"], 1e-9) // 75000 mW -> 75 W
	assert.InDelta(t, 60, byName["sail_device_temperature_celsius"], 1e-9)
	assert.InDelta(t, 1410, byName["sail_device_sm_clock_mhz"], 1e-9)
	assert.InDelta(t, 100*1024, byName["sail_device_pcie_transmit_bytes_per_second"], 1e-9)
}

func TestFallbackKeys(t *testing.T) {
	c := newWithLibrary(migLibrary(), "n")
	keys, err := c.FallbackKeys()
	require.NoError(t, err)
	assert.Equal(t, "2-3", keys["MIG-abc"])
}

// TestUnsupportedSkipped verifies telemetry the library reports as unsupported
// is not emitted as a misleading zero.
func TestUnsupportedSkipped(t *testing.T) {
	inst := sampleInstance()
	inst.metrics.Unsupported = []string{"PowerUsage", "Temperature", "Clocks.SM", "PCIe.Tx"}
	lib := &fakeLibrary{devs: []parentDevice{
		&fakeParent{index: 0, model: "ZW-M890L", mode: hgml.MIGEnabled, instances: []migInstance{inst}},
	}}
	c := newWithLibrary(lib, "n")
	metrics, err := c.Collect()
	require.NoError(t, err)
	names := map[string]bool{}
	for _, m := range metrics {
		names[m.Name] = true
	}
	assert.False(t, names["sail_device_power_usage_watts"], "unsupported power must be skipped")
	assert.False(t, names["sail_device_temperature_celsius"], "unsupported temperature must be skipped")
	assert.False(t, names["sail_device_sm_clock_mhz"], "unsupported SM clock must be skipped")
	assert.False(t, names["sail_device_pcie_transmit_bytes_per_second"], "unsupported PCIe Tx must be skipped")
	assert.True(t, names["sail_device_utilization_percent"], "supported utilization still emitted")
	assert.True(t, names["sail_device_memory_clock_mhz"], "supported memory clock still emitted")
}

func TestNonMIGSkipped(t *testing.T) {
	lib := &fakeLibrary{devs: []parentDevice{
		&fakeParent{index: 0, mode: hgml.MIGDisabled},
	}}
	c := newWithLibrary(lib, "n")
	metrics, err := c.Collect()
	require.NoError(t, err)
	assert.Empty(t, metrics)
}

func TestMIGModeErrorSkipped(t *testing.T) {
	// A degradable status (no MIG capability) is skipped, not fatal.
	lib := &fakeLibrary{devs: []parentDevice{
		&fakeParent{index: 0, modeErr: hgml.ErrNotSupported},
	}}
	c := newWithLibrary(lib, "n")
	metrics, err := c.Collect()
	require.NoError(t, err)
	assert.Empty(t, metrics)
}

// A hard MIG-mode failure (device lost) must abort, not be silently
// treated as a non-MIG device.
func TestMIGModeHardErrorAborts(t *testing.T) {
	lib := &fakeLibrary{devs: []parentDevice{
		&fakeParent{index: 0, modeErr: hgml.ErrDeviceLost},
	}}
	c := newWithLibrary(lib, "n")
	_, err := c.Collect()
	require.Error(t, err)
}

func TestEnumerateErrors(t *testing.T) {
	t.Run("library error", func(t *testing.T) {
		c := newWithLibrary(&fakeLibrary{err: errors.New("boom")}, "n")
		_, err := c.Collect()
		require.Error(t, err)
	})
	t.Run("instance metrics error", func(t *testing.T) {
		inst := sampleInstance()
		inst.err = errors.New("device lost")
		lib := &fakeLibrary{devs: []parentDevice{
			&fakeParent{index: 0, mode: hgml.MIGEnabled, instances: []migInstance{inst}},
		}}
		c := newWithLibrary(lib, "n")
		_, err := c.Collect()
		require.Error(t, err)
	})
}

func TestClose(t *testing.T) {
	lib := &fakeLibrary{}
	c := newWithLibrary(lib, "n")
	require.NoError(t, c.Close())
	assert.True(t, lib.closed)
}
