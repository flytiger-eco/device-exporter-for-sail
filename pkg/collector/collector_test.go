/*
 * Copyright 2026 Zhejiang Runhe Cloud Intelligence Technology Co., Ltd.
 * SPDX-License-Identifier: Apache-2.0
 */

package collector

import (
	"errors"
	"testing"

	"github.com/flytiger-eco/go-hgml/abi"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/flytiger-eco/device-exporter-for-sail/pkg/types"
)

var errUnsupported = errors.New("not supported")

// fakeDevice is a function-field Device double; unset methods report
// errUnsupported so the corresponding metric is skipped.
type fakeDevice struct {
	fieldValuesForScope func([]int, uint32) ([]abi.FieldValue, error)
	indexFn             func() (int, error)
	uuidFn              func() (string, error)
	nameFn              func() (string, error)
	minorFn             func() (uint, error)
	pciFn               func() (string, error)
	numaFn              func() (int, error)
	clockFn             func(abi.ClockType) (uint, error)
	tempFn              func(abi.TemperatureSensors) (uint, error)
	powerFn             func() (uint, error)
	utilFn              func() (uint32, uint32, error)
	memoryFn            func() (uint64, uint64, uint64, error)
	fieldsFn            func([]int) ([]abi.FieldValue, error)
}

func (f *fakeDevice) Index() (int, error) {
	if f.indexFn == nil {
		return 0, errUnsupported
	}
	return f.indexFn()
}
func (f *fakeDevice) UUID() (string, error) {
	if f.uuidFn == nil {
		return "", errUnsupported
	}
	return f.uuidFn()
}
func (f *fakeDevice) Name() (string, error) {
	if f.nameFn == nil {
		return "", errUnsupported
	}
	return f.nameFn()
}
func (f *fakeDevice) MinorNumber() (uint, error) {
	if f.minorFn == nil {
		return 0, errUnsupported
	}
	return f.minorFn()
}
func (f *fakeDevice) PCIBusID() (string, error) {
	if f.pciFn == nil {
		return "", errUnsupported
	}
	return f.pciFn()
}
func (f *fakeDevice) NUMANode() (int, error) {
	if f.numaFn == nil {
		return -1, errUnsupported
	}
	return f.numaFn()
}
func (f *fakeDevice) Handle() uintptr { return 1 }
func (f *fakeDevice) Clock(d abi.ClockType) (uint, error) {
	if f.clockFn == nil {
		return 0, errUnsupported
	}
	return f.clockFn(d)
}
func (f *fakeDevice) MaxClock(abi.ClockType) (uint, error)          { return 0, errUnsupported }
func (f *fakeDevice) ApplicationsClock(abi.ClockType) (uint, error) { return 0, errUnsupported }
func (f *fakeDevice) ClockEventReasons() (uint64, error)            { return 0, errUnsupported }
func (f *fakeDevice) Temperature(s abi.TemperatureSensors) (uint, error) {
	if f.tempFn == nil {
		return 0, errUnsupported
	}
	return f.tempFn(s)
}
func (f *fakeDevice) TemperatureThreshold(abi.TemperatureThreshold) (uint, error) {
	return 0, errUnsupported
}
func (f *fakeDevice) PowerUsage() (uint, error) {
	if f.powerFn == nil {
		return 0, errUnsupported
	}
	return f.powerFn()
}
func (f *fakeDevice) PowerManagementLimit() (uint, error) { return 0, errUnsupported }
func (f *fakeDevice) PowerDefaultLimit() (uint, error)    { return 0, errUnsupported }
func (f *fakeDevice) EnforcedPowerLimit() (uint, error)   { return 0, errUnsupported }
func (f *fakeDevice) PowerLimitConstraints() (uint, uint, error) {
	return 0, 0, errUnsupported
}
func (f *fakeDevice) TotalEnergyConsumption() (uint64, error) { return 0, errUnsupported }
func (f *fakeDevice) UtilizationRates() (uint32, uint32, error) {
	if f.utilFn == nil {
		return 0, 0, errUnsupported
	}
	return f.utilFn()
}
func (f *fakeDevice) EncoderUtilization() (uint, error)        { return 0, errUnsupported }
func (f *fakeDevice) DecoderUtilization() (uint, error)        { return 0, errUnsupported }
func (f *fakeDevice) CoreCount() (uint, error)                 { return 0, errUnsupported }
func (f *fakeDevice) MemoryBusWidth() (uint, error)            { return 0, errUnsupported }
func (f *fakeDevice) Architecture() (uint, error)              { return 0, errUnsupported }
func (f *fakeDevice) ComputeCapability() (int, int, error)     { return 0, 0, errUnsupported }
func (f *fakeDevice) ComputeMode() (uint, error)               { return 0, errUnsupported }
func (f *fakeDevice) ComputeRunningProcessCount() (int, error) { return 0, errUnsupported }
func (f *fakeDevice) Serial() (string, error)                  { return "", errUnsupported }
func (f *fakeDevice) VbiosVersion() (string, error)            { return "", errUnsupported }
func (f *fakeDevice) MemoryInfo() (uint64, uint64, uint64, error) {
	if f.memoryFn == nil {
		return 0, 0, 0, errUnsupported
	}
	return f.memoryFn()
}
func (f *fakeDevice) BAR1Memory() (uint64, uint64, uint64, error) {
	return 0, 0, 0, errUnsupported
}
func (f *fakeDevice) ICNStats() (ICNStats, error)      { return ICNStats{}, errUnsupported }
func (f *fakeDevice) HealthOverall() (uint, error)     { return 1, nil }
func (f *fakeDevice) XIDErrors() (uint64, error)       { return 0, nil }
func (f *fakeDevice) Close() error                     { return nil }
func (f *fakeDevice) PerformanceState() (uint, error)  { return 0, errUnsupported }
func (f *fakeDevice) FanSpeed() (uint, error)          { return 0, errUnsupported }
func (f *fakeDevice) PcieReplayCounter() (uint, error) { return 0, errUnsupported }
func (f *fakeDevice) ViolationTime(abi.PerfPolicyType) (uint64, error) {
	return 0, errUnsupported
}
func (f *fakeDevice) CurrPcieLink() (uint, uint, error) { return 0, 0, errUnsupported }
func (f *fakeDevice) MaxPcieLink() (uint, uint, error)  { return 0, 0, errUnsupported }
func (f *fakeDevice) PcieThroughput(abi.PcieUtilCounter) (uint, error) {
	return 0, errUnsupported
}
func (f *fakeDevice) EccMode() (uint32, uint32, error) { return 0, 0, errUnsupported }
func (f *fakeDevice) TotalEccErrors(abi.MemoryErrorType, abi.EccCounterType) (uint64, error) {
	return 0, errUnsupported
}
func (f *fakeDevice) MemoryErrorCounter(abi.MemoryErrorType, abi.EccCounterType, abi.MemoryLocation) (uint64, error) {
	return 0, errUnsupported
}
func (f *fakeDevice) FieldValuesForScope(ids []int, scope uint32) ([]abi.FieldValue, error) {
	if f.fieldValuesForScope != nil {
		return f.fieldValuesForScope(ids, scope)
	}
	return nil, errUnsupported
}

func (f *fakeDevice) FieldValues(ids []int) ([]abi.FieldValue, error) {
	if f.fieldsFn == nil {
		return nil, errUnsupported
	}
	return f.fieldsFn(ids)
}

type fakeLibrary struct {
	initErr  error
	count    int
	countErr error
	devices  []Device
	shutdown bool
}

func (f *fakeLibrary) Init() error { return f.initErr }
func (f *fakeLibrary) DeviceCount() (int, error) {
	return f.count, f.countErr
}
func (f *fakeLibrary) DeviceByIndex(i int) (Device, error) {
	if i < len(f.devices) {
		return f.devices[i], nil
	}
	return nil, errUnsupported
}
func (f *fakeLibrary) Shutdown() error { f.shutdown = true; return nil }

type fakeGPM struct {
	results []GPMResult
	err     error
}

func (f *fakeGPM) Metrics(uintptr, []uint32) ([]GPMResult, error) { return f.results, f.err }
func (f *fakeGPM) Close() error                                   { return nil }

func sampleDevice() *fakeDevice {
	return &fakeDevice{
		indexFn: func() (int, error) { return 0, nil },
		uuidFn:  func() (string, error) { return "GPU-0", nil },
		nameFn:  func() (string, error) { return "ZW-M890L", nil },
		minorFn: func() (uint, error) { return 0, nil },
		pciFn:   func() (string, error) { return "00000000:01:00.0", nil },
		clockFn: func(d abi.ClockType) (uint, error) {
			if d == abi.ClockSM {
				return 1410, nil
			}
			return 0, errUnsupported
		},
		tempFn: func(s abi.TemperatureSensors) (uint, error) {
			if s == abi.TemperatureGPU {
				return 61, nil
			}
			return 0, errUnsupported
		},
		powerFn:  func() (uint, error) { return 75500, nil }, // milliwatts
		utilFn:   func() (uint32, uint32, error) { return 42, 20, nil },
		memoryFn: func() (uint64, uint64, uint64, error) { return 32 << 30, 28 << 30, 4 << 30, nil },
	}
}

func TestCollect(t *testing.T) {
	lib := &fakeLibrary{count: 1, devices: []Device{sampleDevice()}}
	gpm := &fakeGPM{results: []GPMResult{
		{ID: gpmSMUtil, Value: 0.5},
		{ID: gpmKSDHitRate, Value: 0.9},
		{ID: gpmIcnTotalTx, Value: 1000},
	}}
	c := New(lib, gpm, "node-1")
	require.NoError(t, c.Init())

	metrics, err := c.Collect()
	require.NoError(t, err)
	byName := map[string]types.Metric{}
	for _, m := range metrics {
		byName[m.Name] = m
	}

	assert.InDelta(t, 1410, byName["sail_device_sm_clock_mhz"].Value, 1e-9)
	assert.InDelta(t, 61, byName["sail_device_temperature_celsius"].Value, 1e-9)
	assert.InDelta(t, 75.5, byName["sail_device_power_usage_watts"].Value, 1e-9)
	assert.InDelta(t, 42, byName["sail_device_utilization_percent"].Value, 1e-9)
	assert.InDelta(t, 4<<30, byName["sail_device_memory_used_bytes"].Value, 1e-9)
	assert.InDelta(t, 50, byName["sail_device_sm_utilization_percent"].Value, 1e-9)
	assert.InDelta(t, 90, byName["sail_device_ksd_cache_hit_rate_percent"].Value, 1e-9)
	assert.InDelta(t, 1000*1048576, byName["sail_device_icn_transmit_bytes_per_second"].Value, 1e-9)

	m := byName["sail_device_temperature_celsius"]
	assert.Equal(t, "GPU-0", m.Labels["device"])
	assert.Equal(t, "ZW-M890L", m.Labels["modelName"])
	assert.Equal(t, "node-1", m.Labels["hostname"])
	assert.Equal(t, "0", m.Labels["minor"])
	assert.Equal(t, "00000000:01:00.0", m.Labels["pci_bus_id"])

	// Unsupported accessors are skipped, not rendered.
	_, hasMaxClock := byName["sail_device_max_sm_clock_mhz"]
	assert.False(t, hasMaxClock)
}

// capDevice overrides the capability/identity accessors with supported values.
type capDevice struct{ *fakeDevice }

func (capDevice) CoreCount() (uint, error)                 { return 19456, nil }
func (capDevice) MemoryBusWidth() (uint, error)            { return 4096, nil }
func (capDevice) Architecture() (uint, error)              { return 7, nil }
func (capDevice) ComputeCapability() (int, int, error)     { return 8, 9, nil }
func (capDevice) ComputeMode() (uint, error)               { return 0, nil }
func (capDevice) ComputeRunningProcessCount() (int, error) { return 3, nil }
func (capDevice) Serial() (string, error)                  { return "SN123", nil }
func (capDevice) VbiosVersion() (string, error)            { return "1.3.0", nil }

func TestCollectCapabilityAndInfo(t *testing.T) {
	lib := &fakeLibrary{count: 1, devices: []Device{capDevice{sampleDevice()}}}
	c := New(lib, &fakeGPM{}, "node-1")
	require.NoError(t, c.Init())
	metrics, err := c.Collect()
	require.NoError(t, err)
	byName := map[string]types.Metric{}
	for _, m := range metrics {
		byName[m.Name] = m
	}
	assert.InDelta(t, 19456, byName["sail_device_core_count"].Value, 1e-9)
	assert.InDelta(t, 4096, byName["sail_device_memory_bus_width_bits"].Value, 1e-9)
	assert.InDelta(t, 3, byName["sail_device_compute_running_processes"].Value, 1e-9)
	cm, ok := byName["sail_device_compute_mode"]
	require.True(t, ok, "compute_mode metric must be emitted")
	assert.InDelta(t, 0, cm.Value, 1e-9)
	info, ok := byName["sail_device_info"]
	require.True(t, ok)
	assert.InDelta(t, 1, info.Value, 1e-9)
	assert.Equal(t, "SN123", info.Labels["serial"])
	assert.Equal(t, "1.3.0", info.Labels["vbios_version"])
	assert.Equal(t, "7", info.Labels["architecture"])
	assert.Equal(t, "8.9", info.Labels["compute_capability"])
}

// emptySerialDevice reports an OK-but-empty serial; all other identity reads
// remain unsupported, so no identity field is usable.
type emptySerialDevice struct{ *fakeDevice }

func (emptySerialDevice) Serial() (string, error) { return "", nil }

// sail_device_info is emitted only when at least one identity field is
// readable; an unsupported or empty-only identity must omit the series.
func TestDeviceInfoOmittedWhenUnreadable(t *testing.T) {
	for _, dev := range []Device{sampleDevice(), emptySerialDevice{sampleDevice()}} {
		lib := &fakeLibrary{count: 1, devices: []Device{dev}}
		c := New(lib, &fakeGPM{}, "node")
		require.NoError(t, c.Init())
		metrics, err := c.Collect()
		require.NoError(t, err)
		for _, m := range metrics {
			if m.Name == "sail_device_info" {
				t.Errorf("sail_device_info must be omitted when no identity field is readable (%T)", dev)
			}
		}
	}
}

func TestCollectFieldValues(t *testing.T) {
	dev := sampleDevice()
	dev.fieldsFn = func([]int) ([]abi.FieldValue, error) {
		return []abi.FieldValue{
			{FieldID: fieldRetiredSBE, ValueType: valueTypeUnsignedLongLong, Return: abi.OK, Value: abi.FieldValueData{UllVal: 7}},
			{FieldID: fieldPowerInstant, ValueType: valueTypeUnsignedLongLong, Return: abi.OK, Value: abi.FieldValueData{UllVal: 80000}},
			{FieldID: fieldRemappedCor, ValueType: valueTypeUnsignedLongLong, Return: abi.OK, Value: abi.FieldValueData{UllVal: blankUint64}}, // blank -> skipped
		}, nil
	}
	c := New(&fakeLibrary{count: 1, devices: []Device{dev}}, nil, "n")
	require.NoError(t, c.Init())
	metrics, err := c.Collect()
	require.NoError(t, err)
	byName := map[string]types.Metric{}
	for _, m := range metrics {
		byName[m.Name] = m
	}
	assert.InDelta(t, 7, byName["sail_device_retired_single_bit_errors_total"].Value, 1e-9)
	assert.InDelta(t, 80, byName["sail_device_power_usage_instant_watts"].Value, 1e-9)
	_, hasRemapped := byName["sail_device_correctable_remapped_rows_total"]
	assert.False(t, hasRemapped, "blank field must be skipped")
}

func TestInitErrors(t *testing.T) {
	t.Run("init error", func(t *testing.T) {
		c := New(&fakeLibrary{initErr: errors.New("boom")}, nil, "n")
		require.Error(t, c.Init())
	})
	t.Run("no devices", func(t *testing.T) {
		c := New(&fakeLibrary{count: 0}, nil, "n")
		require.Error(t, c.Init())
	})
	t.Run("not initialized", func(t *testing.T) {
		c := New(&fakeLibrary{}, nil, "n")
		_, err := c.Collect()
		require.Error(t, err)
	})
}

func TestDecodeField(t *testing.T) {
	ok := abi.OK
	cases := []struct {
		name string
		fv   abi.FieldValue
		want float64
		ok   bool
	}{
		{"double", abi.FieldValue{ValueType: valueTypeDouble, Return: ok, Value: abi.FieldValueData{DVal: 75.5}}, 75.5, true},
		{"uint64", abi.FieldValue{ValueType: valueTypeUnsignedLongLong, Return: ok, Value: abi.FieldValueData{UllVal: 42}}, 42, true},
		{"int64", abi.FieldValue{ValueType: valueTypeSignedLongLong, Return: ok, Value: abi.FieldValueData{SllVal: -3}}, -3, true},
		{"uint32", abi.FieldValue{ValueType: valueTypeUnsignedInt, Return: ok, Value: abi.FieldValueData{UIVal: 9}}, 9, true},
		{"blank uint64", abi.FieldValue{ValueType: valueTypeUnsignedLongLong, Return: ok, Value: abi.FieldValueData{UllVal: blankUint64}}, 0, false},
		{"blank int64", abi.FieldValue{ValueType: valueTypeSignedLongLong, Return: ok, Value: abi.FieldValueData{SllVal: blankInt64}}, 0, false},
		{"error return", abi.FieldValue{ValueType: valueTypeDouble, Return: abi.NotSupported, Value: abi.FieldValueData{DVal: 1}}, 0, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			v, ok := decodeField(tc.fv)
			assert.Equal(t, tc.ok, ok)
			if ok {
				assert.InDelta(t, tc.want, v, 1e-9)
			}
		})
	}
}

// TestDecodeCounterPrecision verifies counters above 2^53 are summed exactly
// (no float64 round-trip) and blank sentinels are rejected.
func TestDecodeCounterPrecision(t *testing.T) {
	big := uint64(1<<53 + 12345) // not exactly representable as float64
	fv := abi.FieldValue{ValueType: valueTypeUnsignedLongLong, Return: abi.OK, Value: abi.FieldValueData{UllVal: big}}
	v, ok := decodeCounter(fv)
	require.True(t, ok)
	assert.Equal(t, big, v, "large counter must be preserved exactly")

	blank := abi.FieldValue{ValueType: valueTypeUnsignedLongLong, Return: abi.OK, Value: abi.FieldValueData{UllVal: blankUint64}}
	_, ok = decodeCounter(blank)
	assert.False(t, ok, "blank counter must be rejected")

	wrongType := abi.FieldValue{ValueType: valueTypeDouble, Return: abi.OK, Value: abi.FieldValueData{DVal: 1}}
	_, ok = decodeCounter(wrongType)
	assert.False(t, ok, "non-ULL type must be rejected")
}

func TestCatalogueConsistency(t *testing.T) {
	seen := map[string]bool{}
	for _, spec := range catalogue {
		assert.False(t, seen[spec.name], "duplicate metric %s", spec.name)
		seen[spec.name] = true
		assert.Contains(t, spec.name, "sail_device_")
		assert.NotEmpty(t, spec.help)
		assert.NotNil(t, spec.read)
		if spec.typ == types.Counter {
			assert.True(t, len(spec.name) > 6 && spec.name[len(spec.name)-6:] == "_total",
				"counter %s must end in _total", spec.name)
		}
	}
	assert.NotEmpty(t, fieldIDs())
	assert.NotEmpty(t, gpmIDs())
}
