/*
 * Copyright 2026 Zhejiang Runhe Cloud Intelligence Technology Co., Ltd.
 * SPDX-License-Identifier: Apache-2.0
 */

package collector

import (
	"context"
	"errors"
	"fmt"
	"math/bits"
	"time"

	"github.com/flytiger-eco/go-hgml/abi"
	"github.com/flytiger-eco/go-hgml/events"
	"github.com/flytiger-eco/go-hgml/gpm"
)

// Device is the narrow per-device telemetry surface the collector needs. The
// production adapter wraps a go-hgml abi.Device; tests inject a fake. Methods
// return an error so unsupported queries degrade gracefully (the metric is
// skipped) rather than failing the scrape.
type Device interface {
	Index() (int, error)
	UUID() (string, error)
	Name() (string, error)
	MinorNumber() (uint, error)
	PCIBusID() (string, error)
	NUMANode() (int, error)
	Handle() uintptr

	Clock(domain abi.ClockType) (uint, error)
	MaxClock(domain abi.ClockType) (uint, error)
	ApplicationsClock(domain abi.ClockType) (uint, error)
	ClockEventReasons() (uint64, error)

	Temperature(sensor abi.TemperatureSensors) (uint, error)
	TemperatureThreshold(limit abi.TemperatureThreshold) (uint, error)

	PowerUsage() (uint, error)
	PowerManagementLimit() (uint, error)
	PowerDefaultLimit() (uint, error)
	EnforcedPowerLimit() (uint, error)
	PowerLimitConstraints() (minimum, maximum uint, err error)
	TotalEnergyConsumption() (uint64, error)

	UtilizationRates() (gpu, memory uint32, err error)
	EncoderUtilization() (uint, error)
	DecoderUtilization() (uint, error)
	CoreCount() (uint, error)
	MemoryBusWidth() (uint, error)
	Architecture() (uint, error)
	ComputeCapability() (major, minor int, err error)
	ComputeMode() (uint, error)
	ComputeRunningProcessCount() (int, error)
	Serial() (string, error)
	VbiosVersion() (string, error)
	MemoryInfo() (total, free, used uint64, err error)
	BAR1Memory() (total, free, used uint64, err error)

	CurrPcieLink() (generation, width uint, err error)
	MaxPcieLink() (generation, width uint, err error)
	PcieThroughput(counter abi.PcieUtilCounter) (uint, error)
	PerformanceState() (uint, error)
	FanSpeed() (uint, error)
	PcieReplayCounter() (uint, error)
	ViolationTime(policy abi.PerfPolicyType) (uint64, error)

	EccMode() (current, pending uint32, err error)
	TotalEccErrors(kind abi.MemoryErrorType, scope abi.EccCounterType) (uint64, error)
	MemoryErrorCounter(kind abi.MemoryErrorType, scope abi.EccCounterType, loc abi.MemoryLocation) (uint64, error)
	// ICNStats aggregates ICN link counters across all links: cumulative
	// packet/byte totals (from utilization counters) and error/recovery sums.
	ICNStats() (ICNStats, error)
	// HealthOverall reports a computed overall health status (1 healthy,
	// 0 degraded) derived from volatile ECC and current thermal signals.
	HealthOverall() (uint, error)
	// XIDErrors reports the last critical driver error (XID) code, 0 if none.
	XIDErrors() (uint64, error)
	// Close releases per-device resources (event sets). It must run before the
	// native library is unloaded.
	Close() error

	FieldValues(fieldIDs []int) ([]abi.FieldValue, error)
	// FieldValuesForScope reads scope-aware (per-link) field values. It is the
	// injectable seam for ICN aggregation so the math is unit-testable.
	FieldValuesForScope(fieldIDs []int, scope uint32) ([]abi.FieldValue, error)
}

// ICNStats holds aggregated ICN interconnect counters for a device.
type ICNStats struct {
	// Links is the number of present ICN links; 0 means no ICN hardware, so
	// the ICN metric family is skipped rather than reported as zero.
	Links int
	// Supported records, per counter name, whether at least one present link
	// returned a valid value. A counter degradable on every link is skipped
	// rather than emitted as a fabricated zero.
	Supported       map[string]bool
	TxPackets       uint64
	RxPackets       uint64
	TxBytes         uint64
	RxBytes         uint64
	Errors          uint64 // sum of all link error counters
	EffectiveErrors uint64 // RX packet errors (data-affecting); matches the library's effective-errors
	RecoveryEvents  uint64
	TxPacketsPerSec float64
	RxPacketsPerSec float64
	AggrFEC         uint64
}

// Library is the device-management library surface (go-hgml abi).
type Library interface {
	Init() error
	DeviceCount() (int, error)
	DeviceByIndex(index int) (Device, error)
	Shutdown() error
}

// GPMResult is one computed profiling metric.
type GPMResult struct {
	ID    uint32
	Value float64
	Err   error
}

// GPM computes profiling metrics (utilization ratios, cache hit rates, PCIe/ICN
// throughput) from two device samples.
type GPM interface {
	Metrics(handle uintptr, metricIDs []uint32) ([]GPMResult, error)
	// Close releases any retained samples. It must be called before the native
	// library is unloaded.
	Close() error
}

// hgmlLibrary adapts the go-hgml abi backend to Library.
type hgmlLibrary struct {
	iface abi.Interface
}

// NewHGMLLibrary opens the go-hgml abi backend (libhgml.so via dlopen).
func NewHGMLLibrary() Library {
	return &hgmlLibrary{iface: abi.New()}
}

func (l *hgmlLibrary) Init() error {
	if ret := l.iface.Init(); ret != abi.OK {
		return fmt.Errorf("hgml init: %s", l.iface.ErrorString(ret))
	}
	return nil
}

func (l *hgmlLibrary) DeviceCount() (int, error) {
	n, ret := l.iface.DeviceGetCount()
	if ret != abi.OK {
		return 0, fmt.Errorf("device count: %s", l.iface.ErrorString(ret))
	}
	return n, nil
}

func (l *hgmlLibrary) DeviceByIndex(index int) (Device, error) {
	d, ret := l.iface.DeviceGetHandleByIndex(index)
	if ret != abi.OK {
		return nil, fmt.Errorf("device %d: %s", index, l.iface.ErrorString(ret))
	}
	return &hgmlDevice{d: d}, nil
}

func (l *hgmlLibrary) Shutdown() error {
	if ret := l.iface.Shutdown(); ret != abi.OK {
		return fmt.Errorf("hgml shutdown: %s", l.iface.ErrorString(ret))
	}
	// Do NOT abi.Unload here: the process-wide libhgml handle is shared with
	// the go-hgml product sessions (identity/MIG). Unloading while those
	// sessions are live would dangle their handles. The owner (cmd) unloads
	// once after every session has closed.
	return nil
}

// hgmlDevice adapts abi.Device to Device, converting Status codes to errors.
type hgmlDevice struct {
	d             abi.Device
	prevTxPackets uint64
	prevRxPackets uint64
	prevTime      time.Time
	hasPrev       bool
	xidSet        *events.Set
	lastXID       uint64
}

// statusError carries the HGML status code so callers can classify a failure
// as degradable (absent/unsupported) versus transient without parsing strings.
type statusError struct {
	op  string
	ret abi.Status
}

func (e *statusError) Error() string { return fmt.Sprintf("%s: %s", e.op, e.ret.String()) }

// degradableErr reports whether err carries a degradable HGML status.
func degradableErr(err error) bool {
	var se *statusError
	return errors.As(err, &se) && icnDegradable(se.ret)
}

func (h *hgmlDevice) err(op string, ret abi.Status) error {
	if ret == abi.OK {
		return nil
	}
	return &statusError{op: op, ret: ret}
}

func (h *hgmlDevice) Index() (int, error) {
	v, ret := h.d.GetIndex()
	return v, h.err("index", ret)
}
func (h *hgmlDevice) UUID() (string, error) {
	v, ret := h.d.GetUUID()
	return v, h.err("uuid", ret)
}
func (h *hgmlDevice) Name() (string, error) {
	v, ret := h.d.GetName()
	return v, h.err("name", ret)
}
func (h *hgmlDevice) MinorNumber() (uint, error) {
	v, ret := h.d.GetMinorNumber()
	return v, h.err("minor", ret)
}
func (h *hgmlDevice) PCIBusID() (string, error) {
	v, ret := h.d.GetPciInfo()
	return v.BusID, h.err("pci", ret)
}
func (h *hgmlDevice) NUMANode() (int, error) {
	// NUMA affinity is a bitmask: bit i of word w represents node w*64+i.
	// Decode the first set bit to get the actual node ID (not the word index).
	// The first set node is reported as the device's primary NUMA node; a
	// multi-node affinity is intentionally reduced to a single label value.
	nodes, ret := h.d.GetMemoryAffinity(4, abi.AffinityScopeNode)
	if ret != abi.OK || len(nodes) == 0 {
		return -1, nil
	}
	for w, mask := range nodes {
		if mask != 0 {
			return w*64 + bits.TrailingZeros64(mask), nil
		}
	}
	return -1, nil
}
func (h *hgmlDevice) Handle() uintptr { return uintptr(h.d.Handle()) }

func (h *hgmlDevice) Clock(domain abi.ClockType) (uint, error) {
	v, ret := h.d.GetClockInfo(domain)
	return v, h.err("clock", ret)
}
func (h *hgmlDevice) MaxClock(domain abi.ClockType) (uint, error) {
	v, ret := h.d.GetMaxClockInfo(domain)
	return v, h.err("max clock", ret)
}
func (h *hgmlDevice) ApplicationsClock(domain abi.ClockType) (uint, error) {
	v, ret := h.d.GetApplicationsClock(domain)
	return v, h.err("applications clock", ret)
}
func (h *hgmlDevice) ClockEventReasons() (uint64, error) {
	v, ret := h.d.GetCurrentClocksEventReasons()
	return v, h.err("clock event reasons", ret)
}
func (h *hgmlDevice) Temperature(sensor abi.TemperatureSensors) (uint, error) {
	v, ret := h.d.GetTemperature(sensor)
	return v, h.err("temperature", ret)
}
func (h *hgmlDevice) TemperatureThreshold(limit abi.TemperatureThreshold) (uint, error) {
	v, ret := h.d.GetTemperatureThreshold(limit)
	return v, h.err("temperature threshold", ret)
}
func (h *hgmlDevice) PowerUsage() (uint, error) {
	v, ret := h.d.GetPowerUsage()
	return v, h.err("power usage", ret)
}
func (h *hgmlDevice) PowerManagementLimit() (uint, error) {
	v, ret := h.d.GetPowerManagementLimit()
	return v, h.err("power limit", ret)
}
func (h *hgmlDevice) PowerDefaultLimit() (uint, error) {
	v, ret := h.d.GetPowerManagementDefaultLimit()
	return v, h.err("power default limit", ret)
}
func (h *hgmlDevice) EnforcedPowerLimit() (uint, error) {
	v, ret := h.d.GetEnforcedPowerLimit()
	return v, h.err("enforced power limit", ret)
}
func (h *hgmlDevice) PowerLimitConstraints() (uint, uint, error) {
	lo, hi, ret := h.d.GetPowerManagementLimitConstraints()
	return lo, hi, h.err("power limit constraints", ret)
}
func (h *hgmlDevice) TotalEnergyConsumption() (uint64, error) {
	v, ret := h.d.GetTotalEnergyConsumption()
	return v, h.err("energy", ret)
}
func (h *hgmlDevice) UtilizationRates() (uint32, uint32, error) {
	v, ret := h.d.GetUtilizationRates()
	return v.GPU, v.Memory, h.err("utilization", ret)
}
func (h *hgmlDevice) EncoderUtilization() (uint, error) {
	v, _, ret := h.d.GetEncoderUtilization()
	return v, h.err("encoder utilization", ret)
}
func (h *hgmlDevice) DecoderUtilization() (uint, error) {
	v, _, ret := h.d.GetDecoderUtilization()
	return v, h.err("decoder utilization", ret)
}

func (h *hgmlDevice) CoreCount() (uint, error) {
	v, ret := h.d.GetNumGpuCores()
	return v, h.err("core count", ret)
}
func (h *hgmlDevice) MemoryBusWidth() (uint, error) {
	v, ret := h.d.GetMemoryBusWidth()
	return v, h.err("memory bus width", ret)
}
func (h *hgmlDevice) Architecture() (uint, error) {
	v, ret := h.d.GetArchitecture()
	return uint(v), h.err("architecture", ret)
}
func (h *hgmlDevice) ComputeCapability() (int, int, error) {
	mj, mn, ret := h.d.GetHggcComputeCapability()
	return mj, mn, h.err("compute capability", ret)
}
func (h *hgmlDevice) ComputeMode() (uint, error) {
	v, ret := h.d.GetComputeMode()
	return uint(v), h.err("compute mode", ret)
}
func (h *hgmlDevice) ComputeRunningProcessCount() (int, error) {
	v, ret := h.d.GetComputeRunningProcesses()
	return len(v), h.err("compute running processes", ret)
}
func (h *hgmlDevice) Serial() (string, error) {
	v, ret := h.d.GetSerial()
	return v, h.err("serial", ret)
}
func (h *hgmlDevice) VbiosVersion() (string, error) {
	v, ret := h.d.GetVbiosVersion()
	return v, h.err("vbios version", ret)
}

// mibFloor rounds a byte count down to whole MiB. The management library reports
// framebuffer and BAR1 memory in integer MiB, truncating each field independently
// (so its total/free/used need not sum exactly). Quantizing to MiB keeps these
// gauges consistent with the library's integer-MiB reporting.
func mibFloor(b uint64) uint64 { return b / (1 << 20) * (1 << 20) }

func (h *hgmlDevice) MemoryInfo() (uint64, uint64, uint64, error) {
	v, ret := h.d.GetMemoryInfo()
	return mibFloor(v.Total), mibFloor(v.Free), mibFloor(v.Used), h.err("memory", ret)
}
func (h *hgmlDevice) BAR1Memory() (uint64, uint64, uint64, error) {
	v, ret := h.d.GetBAR1MemoryInfo()
	return mibFloor(v.Total), mibFloor(v.Free), mibFloor(v.Used), h.err("bar1 memory", ret)
}
func (h *hgmlDevice) CurrPcieLink() (uint, uint, error) {
	gen, r1 := h.d.GetCurrPcieLinkGeneration()
	width, r2 := h.d.GetCurrPcieLinkWidth()
	if r1 != abi.OK {
		return 0, 0, h.err("pcie link gen", r1)
	}
	return gen, width, h.err("pcie link width", r2)
}
func (h *hgmlDevice) MaxPcieLink() (uint, uint, error) {
	gen, r1 := h.d.GetMaxPcieLinkGeneration()
	width, r2 := h.d.GetMaxPcieLinkWidth()
	if r1 != abi.OK {
		return 0, 0, h.err("pcie max link gen", r1)
	}
	return gen, width, h.err("pcie max link width", r2)
}
func (h *hgmlDevice) PcieThroughput(counter abi.PcieUtilCounter) (uint, error) {
	v, ret := h.d.GetPcieThroughput(counter)
	return v, h.err("pcie throughput", ret)
}
func (h *hgmlDevice) PerformanceState() (uint, error) {
	v, ret := h.d.GetPerformanceState()
	return uint(v), h.err("performance state", ret)
}
func (h *hgmlDevice) FanSpeed() (uint, error) {
	v, ret := h.d.GetFanSpeed()
	return v, h.err("fan speed", ret)
}
func (h *hgmlDevice) PcieReplayCounter() (uint, error) {
	v, ret := h.d.GetPcieReplayCounter()
	return v, h.err("pcie replay counter", ret)
}
func (h *hgmlDevice) ViolationTime(policy abi.PerfPolicyType) (uint64, error) {
	v, ret := h.d.GetViolationStatus(policy)
	return v.ViolationTime, h.err("violation status", ret)
}
func (h *hgmlDevice) EccMode() (uint32, uint32, error) {
	cur, pend, ret := h.d.GetEccMode()
	return uint32(cur), uint32(pend), h.err("ecc mode", ret)
}
func (h *hgmlDevice) TotalEccErrors(kind abi.MemoryErrorType, scope abi.EccCounterType) (uint64, error) {
	v, ret := h.d.GetTotalEccErrors(kind, scope)
	return v, h.err("ecc errors", ret)
}
func (h *hgmlDevice) MemoryErrorCounter(kind abi.MemoryErrorType, scope abi.EccCounterType, loc abi.MemoryLocation) (uint64, error) {
	v, ret := h.d.GetMemoryErrorCounter(kind, scope, loc)
	return v, h.err("memory error counter", ret)
}

// icnDegradable reports whether a status means "absent/unsupported" (skip)
// rather than a transient failure (which must abort the aggregate so counters
// are not silently reported as zero).
func icnDegradable(ret abi.Status) bool {
	return ret == abi.NotSupported || ret == abi.InvalidArgument || ret == abi.FunctionNotFound
}

// icnPresentLinks enumerates every link index up to abi.IcnLinkMaxLinks and
// collects the present ones. Absent/unsupported indices are skipped (a hole
// does not end enumeration, so present links after a hole are still counted);
// a transient failure returns an error so the aggregate is skipped rather than
// reported as zero.
func (h *hgmlDevice) icnPresentLinks() ([]uint32, error) {
	var links []uint32
	for link := uint(0); link < abi.IcnLinkMaxLinks; link++ {
		_, ret := h.d.GetIcnLinkState(link)
		switch {
		case ret == abi.OK:
			links = append(links, uint32(link))
		case icnDegradable(ret):
			// Absent link index; keep probing for present links after a hole.
		default:
			return nil, fmt.Errorf("icn link %d state: %s", link, ret.String())
		}
	}
	return links, nil
}

func (h *hgmlDevice) ICNStats() (ICNStats, error) {
	links, err := h.icnPresentLinks()
	if err != nil {
		return ICNStats{}, err
	}
	// Both the overall call status and each sample's Return are classified: a
	// degradable (absent/unsupported) result skips that scope, while a transient
	// failure aborts the aggregate so metrics are skipped rather than reported
	// as a misleading zero (which rate() reads as a reset).
	readScope := func(fieldID int, scope uint32) (uint64, bool, error) {
		vals, err := h.FieldValuesForScope([]int{fieldID}, scope)
		if err != nil {
			if degradableErr(err) {
				return 0, false, nil
			}
			return 0, false, fmt.Errorf("icn field %d scope %d: %w", fieldID, scope, err)
		}
		if len(vals) == 0 {
			return 0, false, nil
		}
		fv := vals[0]
		if fv.Return != abi.OK {
			if icnDegradable(fv.Return) {
				return 0, false, nil
			}
			return 0, false, fmt.Errorf("icn field %d scope %d sample: %s", fieldID, scope, fv.Return.String())
		}
		v, ok := decodeCounter(fv)
		return v, ok, nil
	}
	s, err := aggregateICNCounters(links, readScope)
	if err != nil {
		return s, err
	}
	// Packet rates from the cumulative counter delta since the previous scrape.
	now := time.Now()
	if h.hasPrev {
		elapsed := now.Sub(h.prevTime).Seconds()
		if elapsed > 0 {
			// Guard against counter resets (current < previous): a reset would
			// underflow uint64 and produce a spurious spike, so report 0 instead.
			if s.TxPackets >= h.prevTxPackets {
				s.TxPacketsPerSec = float64(s.TxPackets-h.prevTxPackets) / elapsed
			}
			if s.RxPackets >= h.prevRxPackets {
				s.RxPacketsPerSec = float64(s.RxPackets-h.prevRxPackets) / elapsed
			}
		}
	}
	h.prevTxPackets, h.prevRxPackets, h.prevTime, h.hasPrev = s.TxPackets, s.RxPackets, now, true
	return s, nil
}

// aggregateICNCounters sums the per-link (per-scope) ICN counters across the
// present links into device-wide totals. readScope returns (value, ok, error):
// ok=false skips a scope (absent/blank), a non-nil error aborts the aggregate.
// Device-wide TOTAL fields ignore the scope and are read once. It is separated
// from ICNStats so the aggregation math is unit-testable without hardware.
func aggregateICNCounters(links []uint32, readScope func(int, uint32) (uint64, bool, error)) (ICNStats, error) {
	var s ICNStats
	s.Links = len(links)
	s.Supported = make(map[string]bool)
	if len(links) == 0 {
		// No ICN hardware: leave Links=0 so the ICN family is skipped rather
		// than fabricated as idle zeros.
		return s, nil
	}
	// sumField sums a per-link field over the present links, reporting whether
	// any link returned a valid value (so an all-degradable field is skipped).
	sumField := func(fieldID int) (uint64, bool, error) {
		var sum uint64
		var anyOK bool
		for _, scope := range links {
			v, ok, e := readScope(fieldID, scope)
			if e != nil {
				return 0, false, e
			}
			if ok {
				sum += v
				anyOK = true
			}
		}
		return sum, anyOK, nil
	}
	sum2 := func(a, b func() (uint64, bool, error)) (uint64, bool, error) {
		x, ox, e := a()
		if e != nil {
			return 0, false, e
		}
		y, oy, e := b()
		if e != nil {
			return 0, false, e
		}
		return x + y, ox || oy, nil
	}
	// agg stores one counter and records its support so unsupported counters
	// are skipped rather than emitted as zero.
	agg := func(name string, dst *uint64, fn func() (uint64, bool, error)) error {
		v, ok, e := fn()
		if e != nil {
			return e
		}
		*dst = v
		s.Supported[name] = ok
		return nil
	}
	packetTx := func() (uint64, bool, error) { return sumField(icnFieldPacketTotalTx) }
	packetRx := func() (uint64, bool, error) { return sumField(icnFieldPacketTotalRx) }
	errTx := func() (uint64, bool, error) { return sumField(icnFieldPacketErrorTx) }
	errRx := func() (uint64, bool, error) { return sumField(icnFieldPacketErrorRx) }
	for _, c := range []struct {
		name string
		dst  *uint64
		fn   func() (uint64, bool, error)
	}{
		{"TxPackets", &s.TxPackets, packetTx},
		{"RxPackets", &s.RxPackets, packetRx},
		{"Errors", &s.Errors, func() (uint64, bool, error) { return sum2(errTx, errRx) }},
		{"EffectiveErrors", &s.EffectiveErrors, errRx},
		{"RecoveryEvents", &s.RecoveryEvents, func() (uint64, bool, error) { return readScope(icnFieldRecoveryTotal, 0) }},
		{"AggrFEC", &s.AggrFEC, func() (uint64, bool, error) {
			return sum2(func() (uint64, bool, error) { return sumField(icnFieldFeccError) }, func() (uint64, bool, error) { return sumField(icnFieldFecuError) })
		}},
	} {
		if e := agg(c.name, c.dst, c.fn); e != nil {
			return s, e
		}
	}
	txBytes, txOK, e := sumField(icnFieldThroughputRawTx)
	if e != nil {
		return s, e
	}
	rxBytes, rxOK, e := sumField(icnFieldThroughputRawRx)
	if e != nil {
		return s, e
	}
	s.TxBytes = txBytes * 1024 // KiB -> bytes
	s.RxBytes = rxBytes * 1024 // KiB -> bytes
	s.Supported["TxBytes"] = txOK
	s.Supported["RxBytes"] = rxOK
	return s, nil
}

// HealthOverall computes an overall health status from device signals: a
// volatile double-bit ECC error or an over-temperature condition degrades the
// device. 1 means healthy, 0 degraded.
func (h *hgmlDevice) HealthOverall() (uint, error) {
	// Fail closed: a failing health query reports unknown (error), never a
	// false "healthy". Only volatile ECC and current thermal state are used so
	// a historical error does not permanently mark the device degraded.
	ecc, err := h.TotalEccErrors(abi.MemoryErrorUncorrected, abi.EccVolatile)
	if err != nil {
		return 0, err
	}
	if ecc > 0 {
		return 0, nil
	}
	temp, err := h.Temperature(abi.TemperatureGPU)
	if err != nil {
		return 0, err
	}
	limit, err := h.TemperatureThreshold(abi.TemperatureThresholdSlowdown)
	if err != nil {
		return 0, err
	}
	if limit > 0 && temp >= limit {
		return 0, nil
	}
	return 1, nil
}

// XIDErrors drains pending critical driver (XID) events and returns the last
// XID code seen (0 when none). Events are registered once per device.
func (h *hgmlDevice) XIDErrors() (uint64, error) {
	if h.xidSet == nil {
		set, err := events.NewSet()
		if err != nil {
			return 0, err
		}
		if err := set.Register(h.d.Handle(), events.EventXIDCriticalError); err != nil {
			_ = set.Free()
			return 0, err
		}
		h.xidSet = set
	}
	ctx := context.Background()
	for {
		ev, err := h.xidSet.Wait(ctx, 0)
		if err != nil {
			// A timeout means the queue is drained (no pending XID); any other
			// error (device lost, permission, ...) is real and must propagate
			// rather than silently reporting the last known XID.
			if errors.Is(err, events.ErrTimeout) {
				break
			}
			return 0, fmt.Errorf("xid wait: %w", err)
		}
		if ev.EventType == uint64(events.EventXIDCriticalError) {
			h.lastXID = ev.EventData
		}
	}
	return h.lastXID, nil
}

// Close frees the per-device XID event set.
func (h *hgmlDevice) Close() error {
	if h.xidSet != nil {
		err := h.xidSet.Free()
		h.xidSet = nil
		return err
	}
	return nil
}

// HGML per-link ICN field IDs (hgmlDeviceGetFieldValues, scoped by link).
const (
	icnFieldRecoveryTotal   = 59
	icnFieldThroughputRawTx = 140
	icnFieldThroughputRawRx = 141
	icnFieldPacketErrorTx   = 506
	icnFieldPacketErrorRx   = 507
	icnFieldPacketTotalTx   = 508
	icnFieldPacketTotalRx   = 509
	icnFieldFeccError       = 504
	icnFieldFecuError       = 505
)

func (h *hgmlDevice) FieldValues(fieldIDs []int) ([]abi.FieldValue, error) {
	v, ret := abi.DeviceGetFieldValues(h.d.Handle(), fieldIDs)
	return v, h.err("field values", ret)
}

func (h *hgmlDevice) FieldValuesForScope(fieldIDs []int, scope uint32) ([]abi.FieldValue, error) {
	v, ret := abi.DeviceGetFieldValuesForScope(h.d.Handle(), fieldIDs, scope)
	return v, h.err("field values for scope", ret)
}

// hgmlGPM adapts the go-hgml gpm package, keeping the previous sample per device
// so each scrape computes rates over the scrape interval.
type hgmlGPM struct {
	prev        map[uintptr]*gpm.Sample
	enabled     map[uintptr]bool
	owned       map[uintptr]bool
	unsupported map[uintptr]bool
}

// NewHGMLGPM returns the production GPM profiler.
func NewHGMLGPM() GPM {
	return &hgmlGPM{
		prev:        make(map[uintptr]*gpm.Sample),
		enabled:     make(map[uintptr]bool),
		owned:       make(map[uintptr]bool),
		unsupported: make(map[uintptr]bool),
	}
}

// Close frees the retained baseline samples so no handle dangles after the
// native library is unloaded.
func (g *hgmlGPM) Close() error {
	var errs []error
	for h, s := range g.prev {
		if err := s.Free(); err != nil {
			errs = append(errs, fmt.Errorf("free gpm sample: %w", err))
		}
		delete(g.prev, h)
	}
	// Restore GPM streaming only for devices this process enabled, returning
	// the device-global state to what it was before the exporter ran. Devices
	// whose streaming was already on (another consumer) are left untouched.
	for h := range g.owned {
		if err := gpm.SetStreamingEnabled(abi.DeviceHandle(h), false); err != nil {
			// Restore failed: keep ownership recorded and surface the error so
			// a device-global setting left enabled is not silently ignored.
			errs = append(errs, fmt.Errorf("restore gpm streaming: %w", err))
			continue
		}
		delete(g.owned, h)
	}
	return errors.Join(errs...)
}

func (g *hgmlGPM) Metrics(handle uintptr, metricIDs []uint32) ([]GPMResult, error) {
	h := abi.DeviceHandle(handle)
	// Devices that do not support GPM are cached so each scrape does not retry
	// capture and log a failure.
	if g.unsupported[handle] {
		return nil, nil
	}
	// GPM sample capture requires streaming enabled on the device, and GPM
	// capture is exclusive: another consumer (for example a production
	// exporter) holding the device makes Capture report "in use", in which
	// case the GPM metrics are skipped. Only enable streaming when it is not
	// already on, and record ownership so Close can restore the prior state.
	if !g.enabled[handle] {
		supported, err := gpm.Supported(h)
		if err != nil {
			return nil, fmt.Errorf("gpm support: %w", err)
		}
		if !supported {
			g.unsupported[handle] = true
			return nil, nil
		}
		enabled, err := gpm.StreamingEnabled(h)
		if err != nil {
			return nil, fmt.Errorf("gpm query streaming: %w", err)
		}
		if !enabled {
			if err := gpm.SetStreamingEnabled(h, true); err != nil {
				return nil, fmt.Errorf("gpm enable streaming: %w", err)
			}
			g.owned[handle] = true
		}
		g.enabled[handle] = true
	}
	cur, err := gpm.NewSample()
	if err != nil {
		return nil, fmt.Errorf("gpm sample: %w", err)
	}
	if err := cur.Capture(h); err != nil {
		_ = cur.Free()
		// Re-validate streaming on the next scrape: another consumer may have
		// turned it off, so the cached "enabled" flag must not stick forever.
		g.enabled[handle] = false
		return nil, fmt.Errorf("gpm capture: %w", err)
	}
	prev := g.prev[handle]
	if prev == nil {
		// First scrape: store the baseline and skip GPM metrics this scrape
		// (a fabricated 0% would be indistinguishable from idle).
		g.prev[handle] = cur
		return nil, nil
	}
	metrics, err := gpm.Metrics(prev, cur, metricIDs)
	_ = prev.Free()
	g.prev[handle] = cur
	if err != nil {
		return nil, fmt.Errorf("gpm metrics: %w", err)
	}
	out := make([]GPMResult, len(metrics))
	for i, m := range metrics {
		out[i] = GPMResult{ID: m.ID, Value: m.Value, Err: m.Err}
	}
	return out, nil
}
