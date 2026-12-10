/*
 * Copyright 2026 Zhejiang Runhe Cloud Intelligence Technology Co., Ltd.
 * SPDX-License-Identifier: Apache-2.0
 */

package collector

import (
	"errors"
	"math"
	"testing"

	"github.com/flytiger-eco/device-exporter-for-sail/pkg/types"
	"github.com/flytiger-eco/go-hgml/abi"
)

// Aggregation sums only the present links, skips degradable
// scopes, aborts on hard errors, and reads device-wide TOTAL fields once.
func TestAggregateICNCounters(t *testing.T) {
	// readScope returns scope*10 for every field; links are non-contiguous.
	byScope := func(_ int, scope uint32) (uint64, bool, error) {
		return uint64(scope) * 10, true, nil
	}
	s, err := aggregateICNCounters([]uint32{1, 3}, byScope)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if s.Links != 2 || s.TxPackets != 40 { // 1*10 + 3*10
		t.Errorf("Links=%d TxPackets=%d, want 2/40 (sum over present links only)", s.Links, s.TxPackets)
	}
	// TOTAL field is read once (scope 0), not multiplied by the link count.
	if s.RecoveryEvents != 0 { // scope 0 * 10 = 0
		t.Errorf("RecoveryEvents=%d, want 0 (read once at scope 0)", s.RecoveryEvents)
	}

	// A degradable scope is skipped, not fatal.
	skipScope1 := func(_ int, scope uint32) (uint64, bool, error) {
		if scope == 1 {
			return 0, false, nil
		}
		return uint64(scope) * 10, true, nil
	}
	s, err = aggregateICNCounters([]uint32{1, 3}, skipScope1)
	if err != nil || s.TxPackets != 30 {
		t.Errorf("degradable scope: TxPackets=%d err=%v, want 30/nil", s.TxPackets, err)
	}

	// A hard error aborts the aggregate (no misleading zero).
	hardScope1 := func(_ int, scope uint32) (uint64, bool, error) {
		if scope == 1 {
			return 0, false, errors.New("device lost")
		}
		return uint64(scope) * 10, true, nil
	}
	if _, err = aggregateICNCounters([]uint32{1, 3}, hardScope1); err == nil {
		t.Error("hard per-scope error must abort the aggregate")
	}

	// No links: Links=0 so the ICN family is skipped.
	s, err = aggregateICNCounters(nil, byScope)
	if err != nil || s.Links != 0 || s.TxPackets != 0 {
		t.Errorf("no links: %+v err=%v, want Links=0", s, err)
	}
}

// viaICN skips the metric family when no ICN links are present.
func TestViaICNSkipsAbsent(t *testing.T) {
	read := viaICN("TxPackets", func(s ICNStats) uint64 { return s.TxPackets })
	if _, ok := read(&sample{icn: ICNStats{Links: 0, TxPackets: 5}}); ok {
		t.Error("viaICN must skip when Links==0 (no ICN hardware)")
	}
	sup := map[string]bool{"TxPackets": true}
	if v, ok := read(&sample{icn: ICNStats{Links: 2, TxPackets: 5, Supported: sup}}); !ok || v != 5 {
		t.Errorf("viaICN with present links = %v/%v, want 5/true", v, ok)
	}
	if _, ok := read(&sample{icnErr: errors.New("x"), icn: ICNStats{Links: 2, Supported: sup}}); ok {
		t.Error("viaICN must skip on icnErr")
	}
	// A counter degradable on every present link is skipped, not zero.
	if _, ok := read(&sample{icn: ICNStats{Links: 2, Supported: map[string]bool{"TxPackets": false}}}); ok {
		t.Error("viaICN must skip a counter unsupported on every link")
	}
}

// aggregateICNCounters marks a field unsupported when every present link
// is degradable, so the metric is skipped rather than emitted as a zero.
func TestICNAllDegradableFieldSkipped(t *testing.T) {
	// Field 508 (TxPackets) degradable on all links; 509 valid.
	read := func(fieldID int, _ uint32) (uint64, bool, error) {
		if fieldID == icnFieldPacketTotalTx {
			return 0, false, nil
		}
		return 7, true, nil
	}
	s, err := aggregateICNCounters([]uint32{0, 1}, read)
	if err != nil {
		t.Fatal(err)
	}
	if s.Supported["TxPackets"] {
		t.Error("TxPackets degradable on every link must be marked unsupported")
	}
	if !s.Supported["RxPackets"] {
		t.Error("RxPackets valid must be marked supported")
	}
	readSpec := viaICN("TxPackets", func(s ICNStats) uint64 { return s.TxPackets })
	if _, ok := readSpec(&sample{icn: s}); ok {
		t.Error("unsupported ICN counter must be skipped, not emitted as zero")
	}
}

// BER is skipped with no traffic and is overflow-safe for large counters.
func TestICNBitErrorRate(t *testing.T) {
	var berSpec *metricSpec
	for i := range catalogue {
		if catalogue[i].name == "sail_device_icn_effective_ber" {
			berSpec = &catalogue[i]
			break
		}
	}
	if berSpec == nil {
		t.Fatal("BER spec not found")
	}
	sup := map[string]bool{"EffectiveErrors": true, "TxBytes": true, "RxBytes": true}
	// No traffic -> undefined -> skip (not a healthy zero).
	if _, ok := berSpec.read(&sample{icn: ICNStats{Links: 2, Supported: sup}}); ok {
		t.Error("BER with zero traffic must be skipped")
	}
	// Large counters must not overflow uint64 before the float conversion.
	s := &sample{icn: ICNStats{Links: 2, EffectiveErrors: 1, TxBytes: math.MaxUint64 / 16, RxBytes: math.MaxUint64 / 16, Supported: sup}}
	v, ok := berSpec.read(s)
	if !ok || math.IsNaN(v) || math.IsInf(v, 0) || v < 0 {
		t.Errorf("BER with large counters = %v/%v, want a finite non-negative rate", v, ok)
	}
}

// GPM NaN/Inf results are not emitted as metric values.
func TestGPMNaNFiltered(t *testing.T) {
	dev := sampleDevice()
	lib := &fakeLibrary{count: 1, devices: []Device{dev}}
	gpm := &fakeGPM{results: []GPMResult{
		{ID: gpmSMUtil, Value: math.NaN()},
		{ID: gpmSMOccupancy, Value: math.Inf(1)},
		{ID: gpmIntegerUtil, Value: 0.5},
	}}
	c := New(lib, gpm, "node")
	if err := c.Init(); err != nil {
		t.Fatal(err)
	}
	metrics, err := c.Collect()
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range metrics {
		if m.Name == "sail_device_sm_utilization_percent" || m.Name == "sail_device_sm_occupancy_percent" {
			t.Errorf("NaN/Inf GPM metric %s emitted", m.Name)
		}
		if math.IsNaN(m.Value) || math.IsInf(m.Value, 0) {
			t.Errorf("metric %s has non-finite value %v", m.Name, m.Value)
		}
	}
}

// A device whose index/UUID cannot be read is skipped, and duplicate
// identities are rejected, so attribution cannot map a pod to the wrong device.
func TestInitSkipsUnusableAndDuplicateIdentity(t *testing.T) {
	good := sampleDevice() // index 0, GPU-0
	badIndex := sampleDevice()
	badIndex.indexFn = func() (int, error) { return 0, errors.New("index fail") }
	badUUID := sampleDevice()
	badUUID.uuidFn = func() (string, error) { return "", nil }
	dup := sampleDevice() // same index 0 / GPU-0 as good
	lib := &fakeLibrary{count: 4, devices: []Device{good, badIndex, badUUID, dup}}
	c := New(lib, nil, "node")
	if err := c.Init(); err != nil {
		t.Fatal(err)
	}
	if got := len(c.Devices()); got != 1 {
		t.Fatalf("devices = %d, want 1 (unusable + duplicate skipped)", got)
	}
}

// Memory parity: the management library reports framebuffer/BAR1 memory in integer
// MiB, truncating each field independently. The adapter floors to MiB so the gauges
// match the library's integer-MiB reporting (sub-MiB remainders dropped). fakeABIMem
// is a minimal abi.Device double for the memory adapter test.
type fakeABIMem struct {
	abi.Device
	total, free, used uint64
}

func (f *fakeABIMem) GetMemoryInfo() (abi.MemoryInfo, abi.Status) {
	return abi.MemoryInfo{Total: f.total, Free: f.free, Used: f.used}, abi.OK
}

func (f *fakeABIMem) GetBAR1MemoryInfo() (abi.BAR1MemoryInfo, abi.Status) {
	return abi.BAR1MemoryInfo{Total: f.total, Free: f.free, Used: f.used}, abi.OK
}

// Exercise the real adapter (hgmlDevice.MemoryInfo) directly so the MiB
// floor that keeps parity with the library's integer-MiB reporting is enforced,
// not just the catalogue/fake path.
func TestMemoryInfoMiBParity(t *testing.T) {
	h := &hgmlDevice{d: &fakeABIMem{total: 1048699, free: 789, used: 1047910}}
	total, free, used, err := h.MemoryInfo()
	if err != nil {
		t.Fatal(err)
	}
	if total != 1048576 || free != 0 || used != 0 {
		t.Errorf("memory = %d/%d/%d, want MiB-floored 1048576/0/0 (MiB parity)", total, free, used)
	}
}

// BAR1 memory applies the same MiB floor as framebuffer; guard it so the
// parity cannot silently regress on the BAR1 path.
func TestBAR1MemoryMiBParity(t *testing.T) {
	h := &hgmlDevice{d: &fakeABIMem{total: 1048699, free: 789, used: 1047910}}
	total, free, used, err := h.BAR1Memory()
	if err != nil {
		t.Fatal(err)
	}
	if total != 1048576 || free != 0 || used != 0 {
		t.Errorf("bar1 = %d/%d/%d, want MiB-floored 1048576/0/0 (MiB parity)", total, free, used)
	}
}

var _ = types.Gauge
var _ = abi.OK
