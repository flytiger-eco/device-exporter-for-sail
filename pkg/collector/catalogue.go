/*
 * Copyright 2026 Zhejiang Runhe Cloud Intelligence Technology Co., Ltd.
 * SPDX-License-Identifier: Apache-2.0
 */

package collector

import (
	"fmt"

	"github.com/flytiger-eco/go-hgml/abi"

	"github.com/flytiger-eco/device-exporter-for-sail/pkg/types"
)

// Unit-conversion scales.
const (
	milliwattsToWatts = 0.001
	ratioToPercent    = 100.0
	kibToBytes        = 1024.0
	// GPM "PER_SEC" throughput metrics (PCIe/ICN) are assumed to be reported in
	// MiB/s and scaled to bytes/s; the exact firmware unit is pending
	// verification against known traffic (the library does not populate Unit).
	mibToBytes = 1048576.0
)

// sample holds one device's pre-fetched telemetry for a scrape. Field values
// and GPM metrics are batch-queried once per device; each metric spec reads
// from the appropriate source.
type sample struct {
	dev    Device
	fields map[int]float64
	gpm    map[uint32]float64
	icn    ICNStats
	icnErr error
}

// metricSpec defines one Prometheus metric and how to read its raw value from a
// sample. scale converts the raw value to the metric unit. A read returning
// ok=false (unsupported/blank) skips the metric.
type metricSpec struct {
	name  string
	help  string
	typ   types.MetricType
	scale float64
	read  func(*sample) (float64, bool)
}

// viaQuery adapts a typed device accessor into a spec reader.
func viaQuery(fn func(Device) (float64, error)) func(*sample) (float64, bool) {
	return func(s *sample) (float64, bool) {
		v, err := fn(s.dev)
		if err != nil {
			return 0, false
		}
		return v, true
	}
}

// viaField reads a pre-fetched HGML field value by field ID.
func viaField(id int) func(*sample) (float64, bool) {
	return func(s *sample) (float64, bool) {
		v, ok := s.fields[id]
		return v, ok
	}
}

// viaGPM reads a pre-fetched GPM profiling metric by metric ID.
func viaGPM(id uint32) func(*sample) (float64, bool) {
	return func(s *sample) (float64, bool) {
		v, ok := s.gpm[id]
		return v, ok
	}
}

// viaICN reads an aggregated ICN counter from the per-device ICN stats.
func viaICN(name string, fn func(ICNStats) uint64) func(*sample) (float64, bool) {
	return func(s *sample) (float64, bool) {
		if s.icnErr != nil || s.icn.Links == 0 || !s.icn.Supported[name] {
			return 0, false
		}
		return float64(fn(s.icn)), true
	}
}

// u wraps a uint-returning accessor as a float64 query.
func u(fn func(Device) (uint, error)) func(Device) (float64, error) {
	return func(d Device) (float64, error) {
		v, err := fn(d)
		return float64(v), err
	}
}

// HGML field IDs (hgmlDeviceGetFieldValues catalogue) for field-sourced metrics.
const (
	fieldMemoryTemp      = 82
	fieldPowerInstant    = 186
	fieldRetiredSBE      = 29
	fieldRetiredDBE      = 30
	fieldRetiredPending  = 31
	fieldRemappedCor     = 142
	fieldRemappedUnc     = 143
	fieldRemappedPending = 144
	fieldRemappedFailure = 145
)

// GPM metric IDs (hgmlGpmMetricId_t) for profiling-sourced metrics.
const (
	gpmSMUtil        = 2
	gpmSMOccupancy   = 3
	gpmIntegerUtil   = 4
	gpmAnyTensorUtil = 5
	gpmDRAMBWUtil    = 10
	gpmPCIeTxPerSec  = 20
	gpmPCIeRxPerSec  = 21
	gpmIcnTotalRx    = 60
	gpmIcnTotalTx    = 61
	gpmIcnL0Rx       = 62
	gpmIcnL0Tx       = 63
	// maxIcnLink is the highest per-link ICN GPM index defined by the SDK
	// (HGML_GPM_METRIC_ICNLINK_L17_*); per-link specs are generated through it.
	maxIcnLink    = 17
	gpmKSDHitRate = 200
	gpmKVDHitRate = 201
	gpmL2HitRate  = 202
)

// catalogue is the full device telemetry metric set, grouped by domain. It
// mirrors the SAIL device-management supported field matrix; every metric is
// sourced from the SAIL management library (typed accessors, HGML field values
// or GPM profiling), so the exporter carries no vendor field-name branding.
var catalogue = []metricSpec{
	// ---- Clocks (MHz) ----
	{"sail_device_sm_clock_mhz", "SM clock frequency in MHz.", types.Gauge, 1, viaQuery(u(func(d Device) (uint, error) { return d.Clock(abi.ClockSM) }))},
	{"sail_device_memory_clock_mhz", "Memory clock frequency in MHz.", types.Gauge, 1, viaQuery(u(func(d Device) (uint, error) { return d.Clock(abi.ClockMem) }))},
	{"sail_device_video_clock_mhz", "Video clock frequency in MHz.", types.Gauge, 1, viaQuery(u(func(d Device) (uint, error) { return d.Clock(abi.ClockVideo) }))},
	{"sail_device_application_sm_clock_mhz", "Application SM clock frequency in MHz.", types.Gauge, 1, viaQuery(u(func(d Device) (uint, error) { return d.ApplicationsClock(abi.ClockSM) }))},
	{"sail_device_application_memory_clock_mhz", "Application memory clock frequency in MHz.", types.Gauge, 1, viaQuery(u(func(d Device) (uint, error) { return d.ApplicationsClock(abi.ClockMem) }))},
	{"sail_device_max_sm_clock_mhz", "Maximum SM clock frequency in MHz.", types.Gauge, 1, viaQuery(u(func(d Device) (uint, error) { return d.MaxClock(abi.ClockSM) }))},
	{"sail_device_max_memory_clock_mhz", "Maximum memory clock frequency in MHz.", types.Gauge, 1, viaQuery(u(func(d Device) (uint, error) { return d.MaxClock(abi.ClockMem) }))},
	{"sail_device_max_video_clock_mhz", "Maximum video clock frequency in MHz.", types.Gauge, 1, viaQuery(u(func(d Device) (uint, error) { return d.MaxClock(abi.ClockVideo) }))},
	{"sail_device_clocks_event_reasons", "Bitmask of current clock-event reasons.", types.Gauge, 1, viaQuery(func(d Device) (float64, error) { v, e := d.ClockEventReasons(); return float64(v), e })},

	// ---- Temperature (degrees Celsius) ----
	{"sail_device_temperature_celsius", "Device temperature in degrees Celsius.", types.Gauge, 1, viaQuery(u(func(d Device) (uint, error) { return d.Temperature(abi.TemperatureGPU) }))},
	{"sail_device_memory_temperature_celsius", "Memory temperature in degrees Celsius.", types.Gauge, 1, viaField(fieldMemoryTemp)},
	{"sail_device_max_operating_temperature_celsius", "Device maximum operating temperature in degrees Celsius.", types.Gauge, 1, viaQuery(u(func(d Device) (uint, error) { return d.TemperatureThreshold(abi.TemperatureThresholdGpuMax) }))},
	{"sail_device_memory_max_operating_temperature_celsius", "Memory maximum operating temperature in degrees Celsius.", types.Gauge, 1, viaQuery(u(func(d Device) (uint, error) { return d.TemperatureThreshold(abi.TemperatureThresholdMemMax) }))},
	{"sail_device_slowdown_temperature_celsius", "Device slowdown temperature threshold in degrees Celsius.", types.Gauge, 1, viaQuery(u(func(d Device) (uint, error) { return d.TemperatureThreshold(abi.TemperatureThresholdSlowdown) }))},
	{"sail_device_shutdown_temperature_celsius", "Device shutdown temperature threshold in degrees Celsius.", types.Gauge, 1, viaQuery(u(func(d Device) (uint, error) { return d.TemperatureThreshold(abi.TemperatureThresholdShutdown) }))},

	// ---- Power (watts) and energy (millijoules) ----
	{"sail_device_power_usage_watts", "Device power draw in watts.", types.Gauge, milliwattsToWatts, viaQuery(u(Device.PowerUsage))},
	{"sail_device_power_usage_instant_watts", "Instantaneous device power draw in watts.", types.Gauge, milliwattsToWatts, viaField(fieldPowerInstant)},
	{"sail_device_power_management_limit_watts", "Configured power management limit in watts.", types.Gauge, milliwattsToWatts, viaQuery(u(Device.PowerManagementLimit))},
	{"sail_device_power_management_limit_default_watts", "Default power management limit in watts.", types.Gauge, milliwattsToWatts, viaQuery(u(Device.PowerDefaultLimit))},
	{"sail_device_enforced_power_limit_watts", "Enforced power limit in watts.", types.Gauge, milliwattsToWatts, viaQuery(u(Device.EnforcedPowerLimit))},
	{"sail_device_power_management_limit_min_watts", "Minimum power management limit in watts.", types.Gauge, milliwattsToWatts, viaQuery(func(d Device) (float64, error) { lo, _, e := d.PowerLimitConstraints(); return float64(lo), e })},
	{"sail_device_power_management_limit_max_watts", "Maximum power management limit in watts.", types.Gauge, milliwattsToWatts, viaQuery(func(d Device) (float64, error) { _, hi, e := d.PowerLimitConstraints(); return float64(hi), e })},
	{"sail_device_energy_consumption_millijoules_total", "Total device energy consumption in millijoules since the driver was loaded.", types.Counter, 1, viaQuery(func(d Device) (float64, error) { v, e := d.TotalEnergyConsumption(); return float64(v), e })},

	// ---- Utilization (percent) ----
	{"sail_device_utilization_percent", "Compute utilization as a percentage (0-100).", types.Gauge, 1, viaQuery(func(d Device) (float64, error) { gpu, _, e := d.UtilizationRates(); return float64(gpu), e })},
	{"sail_device_memory_utilization_percent", "Memory-bandwidth utilization as a percentage (0-100).", types.Gauge, 1, viaQuery(func(d Device) (float64, error) { _, mem, e := d.UtilizationRates(); return float64(mem), e })},
	{"sail_device_encoder_utilization_percent", "Encoder utilization as a percentage (0-100).", types.Gauge, 1, viaQuery(u(Device.EncoderUtilization))},
	{"sail_device_decoder_utilization_percent", "Decoder utilization as a percentage (0-100).", types.Gauge, 1, viaQuery(u(Device.DecoderUtilization))},

	// ---- PCIe link state ----
	{"sail_device_pcie_link_generation", "Current PCIe link generation.", types.Gauge, 1, viaQuery(func(d Device) (float64, error) { gen, _, e := d.CurrPcieLink(); return float64(gen), e })},
	{"sail_device_pcie_link_width", "Current PCIe link width.", types.Gauge, 1, viaQuery(func(d Device) (float64, error) { _, width, e := d.CurrPcieLink(); return float64(width), e })},
	{"sail_device_pcie_max_link_generation", "Maximum PCIe link generation.", types.Gauge, 1, viaQuery(func(d Device) (float64, error) { gen, _, e := d.MaxPcieLink(); return float64(gen), e })},
	{"sail_device_pcie_max_link_width", "Maximum PCIe link width.", types.Gauge, 1, viaQuery(func(d Device) (float64, error) { _, width, e := d.MaxPcieLink(); return float64(width), e })},

	// ---- Framebuffer memory (bytes) ----
	{"sail_device_memory_total_bytes", "Total framebuffer memory in bytes.", types.Gauge, 1, viaQuery(func(d Device) (float64, error) { total, _, _, e := d.MemoryInfo(); return float64(total), e })},
	{"sail_device_memory_free_bytes", "Free framebuffer memory in bytes.", types.Gauge, 1, viaQuery(func(d Device) (float64, error) { _, free, _, e := d.MemoryInfo(); return float64(free), e })},
	{"sail_device_memory_used_bytes", "Used framebuffer memory in bytes.", types.Gauge, 1, viaQuery(func(d Device) (float64, error) { _, _, used, e := d.MemoryInfo(); return float64(used), e })},
	{"sail_device_bar1_total_bytes", "Total BAR1 (CPU-visible device) memory in bytes.", types.Gauge, 1, viaQuery(func(d Device) (float64, error) { total, _, _, e := d.BAR1Memory(); return float64(total), e })},
	{"sail_device_bar1_free_bytes", "Free BAR1 memory in bytes.", types.Gauge, 1, viaQuery(func(d Device) (float64, error) { _, free, _, e := d.BAR1Memory(); return float64(free), e })},
	{"sail_device_bar1_used_bytes", "Used BAR1 memory in bytes.", types.Gauge, 1, viaQuery(func(d Device) (float64, error) { _, _, used, e := d.BAR1Memory(); return float64(used), e })},

	// ---- Device capability and usage ----
	{"sail_device_core_count", "Number of device compute cores.", types.Gauge, 1, viaQuery(u(Device.CoreCount))},
	{"sail_device_memory_bus_width_bits", "Memory bus width in bits.", types.Gauge, 1, viaQuery(u(Device.MemoryBusWidth))},
	{"sail_device_compute_mode", "Compute mode (0 default, 1 exclusive-thread, 2 prohibited, 3 exclusive-process).", types.Gauge, 1, viaQuery(u(Device.ComputeMode))},
	{"sail_device_compute_running_processes", "Number of compute processes currently running on the device.", types.Gauge, 1, viaQuery(func(d Device) (float64, error) { n, e := d.ComputeRunningProcessCount(); return float64(n), e })},

	// ---- ECC mode and counters ----
	{"sail_device_ecc_mode_current", "Current ECC mode (0 disabled, 1 enabled).", types.Gauge, 1, viaQuery(func(d Device) (float64, error) { cur, _, e := d.EccMode(); return float64(cur), e })},
	{"sail_device_ecc_mode_pending", "Pending ECC mode (0 disabled, 1 enabled).", types.Gauge, 1, viaQuery(func(d Device) (float64, error) { _, pend, e := d.EccMode(); return float64(pend), e })},
	{"sail_device_ecc_single_bit_volatile_total", "Total single-bit volatile ECC errors.", types.Counter, 1, viaQuery(func(d Device) (float64, error) {
		v, e := d.TotalEccErrors(abi.MemoryErrorCorrected, abi.EccVolatile)
		return float64(v), e
	})},
	{"sail_device_ecc_double_bit_volatile_total", "Total double-bit volatile ECC errors.", types.Counter, 1, viaQuery(func(d Device) (float64, error) {
		v, e := d.TotalEccErrors(abi.MemoryErrorUncorrected, abi.EccVolatile)
		return float64(v), e
	})},
	{"sail_device_ecc_single_bit_aggregate_total", "Total single-bit aggregate ECC errors.", types.Counter, 1, viaQuery(func(d Device) (float64, error) {
		v, e := d.TotalEccErrors(abi.MemoryErrorCorrected, abi.EccAggregate)
		return float64(v), e
	})},
	{"sail_device_ecc_double_bit_aggregate_total", "Total double-bit aggregate ECC errors.", types.Counter, 1, viaQuery(func(d Device) (float64, error) {
		v, e := d.TotalEccErrors(abi.MemoryErrorUncorrected, abi.EccAggregate)
		return float64(v), e
	})},
	{"sail_device_ecc_single_bit_volatile_device_total", "Total single-bit volatile device ECC errors.", types.Counter, 1, viaQuery(func(d Device) (float64, error) {
		v, e := d.MemoryErrorCounter(abi.MemoryErrorCorrected, abi.EccVolatile, abi.MemoryLocationDeviceMemory)
		return float64(v), e
	})},
	{"sail_device_ecc_double_bit_volatile_device_total", "Total double-bit volatile device ECC errors.", types.Counter, 1, viaQuery(func(d Device) (float64, error) {
		v, e := d.MemoryErrorCounter(abi.MemoryErrorUncorrected, abi.EccVolatile, abi.MemoryLocationDeviceMemory)
		return float64(v), e
	})},
	{"sail_device_ecc_single_bit_aggregate_device_total", "Total single-bit aggregate device ECC errors.", types.Counter, 1, viaQuery(func(d Device) (float64, error) {
		v, e := d.MemoryErrorCounter(abi.MemoryErrorCorrected, abi.EccAggregate, abi.MemoryLocationDeviceMemory)
		return float64(v), e
	})},
	{"sail_device_ecc_double_bit_aggregate_device_total", "Total double-bit aggregate device ECC errors.", types.Counter, 1, viaQuery(func(d Device) (float64, error) {
		v, e := d.MemoryErrorCounter(abi.MemoryErrorUncorrected, abi.EccAggregate, abi.MemoryLocationDeviceMemory)
		return float64(v), e
	})},

	// ---- Retired pages and row remapping ----
	{"sail_device_retired_single_bit_errors_total", "Total pages retired due to single-bit errors.", types.Counter, 1, viaField(fieldRetiredSBE)},
	{"sail_device_retired_double_bit_errors_total", "Total pages retired due to double-bit errors.", types.Counter, 1, viaField(fieldRetiredDBE)},
	{"sail_device_retired_pending", "Whether page retirement is pending (1) or not (0).", types.Gauge, 1, viaField(fieldRetiredPending)},
	{"sail_device_correctable_remapped_rows_total", "Total rows remapped for correctable errors.", types.Counter, 1, viaField(fieldRemappedCor)},
	{"sail_device_uncorrectable_remapped_rows_total", "Total rows remapped for uncorrectable errors.", types.Counter, 1, viaField(fieldRemappedUnc)},
	{"sail_device_row_remap_pending", "Whether row remapping is pending (1) or not (0).", types.Gauge, 1, viaField(fieldRemappedPending)},
	{"sail_device_row_remap_failure", "Whether row remapping has failed (1) or not (0).", types.Gauge, 1, viaField(fieldRemappedFailure)},

	// ---- Profiling activity ratios (0-1 -> percent) ----
	{"sail_device_sm_utilization_percent", "Fraction of cycles an SM has at least one warp assigned, as a percentage (0-100).", types.Gauge, ratioToPercent, viaGPM(gpmSMUtil)},
	{"sail_device_sm_occupancy_percent", "Fraction of the maximum warps resident on an SM, as a percentage (0-100).", types.Gauge, ratioToPercent, viaGPM(gpmSMOccupancy)},
	{"sail_device_tensor_pipe_utilization_percent", "Fraction of cycles the tensor pipe is active, as a percentage (0-100).", types.Gauge, ratioToPercent, viaGPM(gpmAnyTensorUtil)},
	{"sail_device_dram_utilization_percent", "Fraction of cycles the device memory interface is active, as a percentage (0-100).", types.Gauge, ratioToPercent, viaGPM(gpmDRAMBWUtil)},
	{"sail_device_integer_pipe_utilization_percent", "Fraction of cycles the integer pipe is active, as a percentage (0-100).", types.Gauge, ratioToPercent, viaGPM(gpmIntegerUtil)},

	// ---- SAIL cache hit-rate ratios (0-1 -> percent) ----
	{"sail_device_ksd_cache_hit_rate_percent", "KSD cache hit rate as a percentage (0-100).", types.Gauge, ratioToPercent, viaGPM(gpmKSDHitRate)},
	{"sail_device_kvd_cache_hit_rate_percent", "KVD cache hit rate as a percentage (0-100).", types.Gauge, ratioToPercent, viaGPM(gpmKVDHitRate)},
	{"sail_device_l2_cache_hit_rate_percent", "L2 cache hit rate as a percentage (0-100).", types.Gauge, ratioToPercent, viaGPM(gpmL2HitRate)},

	// ---- PCIe and ICN throughput (bytes per second) ----
	// GPM *_PER_SEC metrics are reported in MiB/s; convert to bytes/s with
	// mibToBytes. The exact firmware unit should be confirmed against known
	// traffic (see the unit-verification note in the README).
	{"sail_device_pcie_transmit_bytes_per_second", "Rate of data transmitted over the PCIe bus in bytes per second.", types.Gauge, mibToBytes, viaGPM(gpmPCIeTxPerSec)},
	{"sail_device_pcie_receive_bytes_per_second", "Rate of data received over the PCIe bus in bytes per second.", types.Gauge, mibToBytes, viaGPM(gpmPCIeRxPerSec)},
	{"sail_device_icn_transmit_bytes_per_second", "Rate of data transmitted over the ICN interconnect in bytes per second.", types.Gauge, mibToBytes, viaGPM(gpmIcnTotalTx)},
	{"sail_device_icn_receive_bytes_per_second", "Rate of data received over the ICN interconnect in bytes per second.", types.Gauge, mibToBytes, viaGPM(gpmIcnTotalRx)},
	// Per-link ICN throughput specs (link0..maxIcnLink) are generated in init().

	// ---- ICN aggregate counters (summed across links) ----
	{"sail_device_icn_transmit_packets_total", "Total packets transmitted over the ICN interconnect.", types.Counter, 1, viaICN("TxPackets", func(s ICNStats) uint64 { return s.TxPackets })},
	{"sail_device_icn_receive_packets_total", "Total packets received over the ICN interconnect.", types.Counter, 1, viaICN("RxPackets", func(s ICNStats) uint64 { return s.RxPackets })},
	{"sail_device_icn_transmit_bytes_total", "Total bytes transmitted over the ICN interconnect.", types.Counter, 1, viaICN("TxBytes", func(s ICNStats) uint64 { return s.TxBytes })},
	{"sail_device_icn_receive_bytes_total", "Total bytes received over the ICN interconnect.", types.Counter, 1, viaICN("RxBytes", func(s ICNStats) uint64 { return s.RxBytes })},
	{"sail_device_icn_errors_total", "Total ICN packet errors summed over the present links (TX plus RX packet error counters).", types.Counter, 1, viaICN("Errors", func(s ICNStats) uint64 { return s.Errors })},
	{"sail_device_icn_effective_errors_total", "Total data-affecting ICN errors (received packet errors).", types.Counter, 1, viaICN("EffectiveErrors", func(s ICNStats) uint64 { return s.EffectiveErrors })},
	{"sail_device_icn_link_recovery_total", "Total ICN link recovery events.", types.Counter, 1, viaICN("RecoveryEvents", func(s ICNStats) uint64 { return s.RecoveryEvents })},
	{"sail_device_icn_effective_ber", "ICN effective bit error rate (data-affecting errors per bit).", types.Gauge, 1, func(s *sample) (float64, bool) {
		if s.icnErr != nil || s.icn.Links == 0 || !s.icn.Supported["EffectiveErrors"] || !s.icn.Supported["TxBytes"] || !s.icn.Supported["RxBytes"] {
			return 0, false
		}
		// Convert to float64 before scaling so a large byte sum cannot overflow
		// uint64; with no traffic the rate is undefined, so skip it rather than
		// report a misleading healthy zero.
		bits := (float64(s.icn.TxBytes) + float64(s.icn.RxBytes)) * 8
		if bits == 0 {
			return 0, false
		}
		return float64(s.icn.EffectiveErrors) / bits, true
	}},
	{"sail_device_icn_transmit_packets_per_second", "ICN transmit packet rate.", types.Gauge, 1, func(s *sample) (float64, bool) {
		if s.icnErr != nil || s.icn.Links == 0 || !s.icn.Supported["TxPackets"] {
			return 0, false
		}
		return s.icn.TxPacketsPerSec, true
	}},
	{"sail_device_icn_receive_packets_per_second", "ICN receive packet rate.", types.Gauge, 1, func(s *sample) (float64, bool) {
		if s.icnErr != nil || s.icn.Links == 0 || !s.icn.Supported["RxPackets"] {
			return 0, false
		}
		return s.icn.RxPacketsPerSec, true
	}},
	{"sail_device_icn_bandwidth_total_bytes_per_second", "Total ICN interconnect bandwidth (transmit + receive) in bytes per second.", types.Gauge, mibToBytes, func(s *sample) (float64, bool) {
		tx, okTx := s.gpm[gpmIcnTotalTx]
		rx, okRx := s.gpm[gpmIcnTotalRx]
		// Require both directions so a partial sum is not exported as "total".
		if !okTx || !okRx {
			return 0, false
		}
		return tx + rx, true
	}},
	{"sail_device_health_overall", "Overall device health (1 healthy, 0 degraded), computed from volatile ECC and current thermal signals.", types.Gauge, 1, viaQuery(func(d Device) (float64, error) { v, e := d.HealthOverall(); return float64(v), e })},
	{"sail_device_xid_errors", "Last critical driver error (XID) code, 0 when none.", types.Gauge, 1, viaQuery(func(d Device) (float64, error) { v, e := d.XIDErrors(); return float64(v), e })},

	// ---- Performance state, fan, PCIe replay / throughput ----
	{"sail_device_performance_state", "Device performance state (0-15; 0 is highest).", types.Gauge, 1, viaQuery(func(d Device) (float64, error) { v, e := d.PerformanceState(); return float64(v), e })},
	{"sail_device_fan_speed_percent", "Device fan speed as a percentage (0-100).", types.Gauge, 1, viaQuery(func(d Device) (float64, error) { v, e := d.FanSpeed(); return float64(v), e })},
	{"sail_device_pcie_replay_total", "Total PCIe replay events.", types.Counter, 1, viaQuery(func(d Device) (float64, error) { v, e := d.PcieReplayCounter(); return float64(v), e })},
	{"sail_device_pcie_transmit_throughput_bytes_per_second", "PCIe transmit throughput in bytes per second.", types.Gauge, kibToBytes, viaQuery(func(d Device) (float64, error) { v, e := d.PcieThroughput(abi.PcieUtilTxBytes); return float64(v), e })},
	{"sail_device_pcie_receive_throughput_bytes_per_second", "PCIe receive throughput in bytes per second.", types.Gauge, kibToBytes, viaQuery(func(d Device) (float64, error) { v, e := d.PcieThroughput(abi.PcieUtilRxBytes); return float64(v), e })},

	// ---- Per-location ECC counters (L1/L2/register/texture) ----
	{"sail_device_ecc_single_bit_volatile_l1_total", "L1 cache single-bit volatile ECC errors.", types.Counter, 1, viaQuery(eccLoc(abi.MemoryErrorCorrected, abi.EccVolatile, abi.MemoryLocationL1Cache))},
	{"sail_device_ecc_double_bit_volatile_l1_total", "L1 cache double-bit volatile ECC errors.", types.Counter, 1, viaQuery(eccLoc(abi.MemoryErrorUncorrected, abi.EccVolatile, abi.MemoryLocationL1Cache))},
	{"sail_device_ecc_single_bit_aggregate_l1_total", "L1 cache single-bit aggregate ECC errors.", types.Counter, 1, viaQuery(eccLoc(abi.MemoryErrorCorrected, abi.EccAggregate, abi.MemoryLocationL1Cache))},
	{"sail_device_ecc_double_bit_aggregate_l1_total", "L1 cache double-bit aggregate ECC errors.", types.Counter, 1, viaQuery(eccLoc(abi.MemoryErrorUncorrected, abi.EccAggregate, abi.MemoryLocationL1Cache))},
	{"sail_device_ecc_single_bit_volatile_l2_total", "L2 cache single-bit volatile ECC errors.", types.Counter, 1, viaQuery(eccLoc(abi.MemoryErrorCorrected, abi.EccVolatile, abi.MemoryLocationL2Cache))},
	{"sail_device_ecc_double_bit_volatile_l2_total", "L2 cache double-bit volatile ECC errors.", types.Counter, 1, viaQuery(eccLoc(abi.MemoryErrorUncorrected, abi.EccVolatile, abi.MemoryLocationL2Cache))},
	{"sail_device_ecc_single_bit_aggregate_l2_total", "L2 cache single-bit aggregate ECC errors.", types.Counter, 1, viaQuery(eccLoc(abi.MemoryErrorCorrected, abi.EccAggregate, abi.MemoryLocationL2Cache))},
	{"sail_device_ecc_double_bit_aggregate_l2_total", "L2 cache double-bit aggregate ECC errors.", types.Counter, 1, viaQuery(eccLoc(abi.MemoryErrorUncorrected, abi.EccAggregate, abi.MemoryLocationL2Cache))},
	{"sail_device_ecc_single_bit_volatile_register_total", "Register file single-bit volatile ECC errors.", types.Counter, 1, viaQuery(eccLoc(abi.MemoryErrorCorrected, abi.EccVolatile, abi.MemoryLocationRegisterFile))},
	{"sail_device_ecc_double_bit_volatile_register_total", "Register file double-bit volatile ECC errors.", types.Counter, 1, viaQuery(eccLoc(abi.MemoryErrorUncorrected, abi.EccVolatile, abi.MemoryLocationRegisterFile))},
	{"sail_device_ecc_single_bit_aggregate_register_total", "Register file single-bit aggregate ECC errors.", types.Counter, 1, viaQuery(eccLoc(abi.MemoryErrorCorrected, abi.EccAggregate, abi.MemoryLocationRegisterFile))},
	{"sail_device_ecc_double_bit_aggregate_register_total", "Register file double-bit aggregate ECC errors.", types.Counter, 1, viaQuery(eccLoc(abi.MemoryErrorUncorrected, abi.EccAggregate, abi.MemoryLocationRegisterFile))},
	{"sail_device_ecc_single_bit_volatile_texture_total", "Texture memory single-bit volatile ECC errors.", types.Counter, 1, viaQuery(eccLoc(abi.MemoryErrorCorrected, abi.EccVolatile, abi.MemoryLocationTextureMemory))},
	{"sail_device_ecc_double_bit_volatile_texture_total", "Texture memory double-bit volatile ECC errors.", types.Counter, 1, viaQuery(eccLoc(abi.MemoryErrorUncorrected, abi.EccVolatile, abi.MemoryLocationTextureMemory))},
	{"sail_device_ecc_single_bit_aggregate_texture_total", "Texture memory single-bit aggregate ECC errors.", types.Counter, 1, viaQuery(eccLoc(abi.MemoryErrorCorrected, abi.EccAggregate, abi.MemoryLocationTextureMemory))},
	{"sail_device_ecc_double_bit_aggregate_texture_total", "Texture memory double-bit aggregate ECC errors.", types.Counter, 1, viaQuery(eccLoc(abi.MemoryErrorUncorrected, abi.EccAggregate, abi.MemoryLocationTextureMemory))},

	// ---- Throttling violation durations ----
	{"sail_device_power_violation_seconds_total", "Throttling duration due to power constraints.", types.Counter, 1e-6, viaQuery(violation(abi.PerfPolicyPower))},
	{"sail_device_thermal_violation_seconds_total", "Throttling duration due to thermal constraints.", types.Counter, 1e-6, viaQuery(violation(abi.PerfPolicyThermal))},
	{"sail_device_sync_boost_violation_seconds_total", "Throttling duration due to sync-boost constraints.", types.Counter, 1e-6, viaQuery(violation(abi.PerfPolicySyncBoost))},
	{"sail_device_board_limit_violation_seconds_total", "Throttling duration due to board limit constraints.", types.Counter, 1e-6, viaQuery(violation(abi.PerfPolicyBoardLimit))},
	{"sail_device_low_utilization_violation_seconds_total", "Throttling duration due to low utilization constraints.", types.Counter, 1e-6, viaQuery(violation(abi.PerfPolicyLowUtilization))},
	{"sail_device_reliability_violation_seconds_total", "Throttling duration due to reliability constraints.", types.Counter, 1e-6, viaQuery(violation(abi.PerfPolicyReliability))},

	// ---- Aggregated ICN FEC correction counts ----
	{"sail_device_icn_aggr_fec_total", "Aggregated ICN FEC error-correction counts.", types.Counter, 1, viaICN("AggrFEC", func(s ICNStats) uint64 { return s.AggrFEC })},
}

// eccLoc builds a query for a per-location ECC counter.
func eccLoc(kind abi.MemoryErrorType, scope abi.EccCounterType, loc abi.MemoryLocation) func(Device) (float64, error) {
	return func(d Device) (float64, error) {
		v, e := d.MemoryErrorCounter(kind, scope, loc)
		return float64(v), e
	}
}

// violation builds a query for a throttling violation duration (microseconds).
func violation(policy abi.PerfPolicyType) func(Device) (float64, error) {
	return func(d Device) (float64, error) {
		v, e := d.ViolationTime(policy)
		return float64(v), e
	}
}

// fieldIDs returns the distinct HGML field IDs the catalogue queries.
func fieldIDs() []int {
	var out []int
	for id := range fieldIDSet {
		out = append(out, id)
	}
	return out
}

// fieldIDSet is the set of HGML field IDs queried by the catalogue.
var fieldIDSet = map[int]struct{}{
	fieldMemoryTemp: {}, fieldPowerInstant: {},
	fieldRetiredSBE: {}, fieldRetiredDBE: {}, fieldRetiredPending: {},
	fieldRemappedCor: {}, fieldRemappedUnc: {}, fieldRemappedPending: {}, fieldRemappedFailure: {},
}

// gpmIDs returns the distinct GPM metric IDs the catalogue queries.
func gpmIDs() []uint32 {
	var out []uint32
	for id := range gpmIDSet {
		out = append(out, id)
	}
	return out
}

// gpmIDSet is the set of GPM metric IDs queried by the catalogue.
var gpmIDSet = func() map[uint32]struct{} {
	m := map[uint32]struct{}{
		gpmSMUtil: {}, gpmSMOccupancy: {}, gpmIntegerUtil: {}, gpmAnyTensorUtil: {}, gpmDRAMBWUtil: {},
		gpmPCIeTxPerSec: {}, gpmPCIeRxPerSec: {}, gpmIcnTotalRx: {}, gpmIcnTotalTx: {},
		gpmKSDHitRate: {}, gpmKVDHitRate: {}, gpmL2HitRate: {},
	}
	for link := 0; link <= maxIcnLink; link++ {
		m[gpmIcnL0Rx+uint32(link*2)] = struct{}{}
		m[gpmIcnL0Tx+uint32(link*2)] = struct{}{}
	}
	return m
}()

// init generates the per-link ICN throughput specs for links 0..maxIcnLink so
// devices with more than seven links are not silently truncated.
func init() {
	for link := 0; link <= maxIcnLink; link++ {
		tx := gpmIcnL0Tx + uint32(link*2)
		rx := gpmIcnL0Rx + uint32(link*2)
		catalogue = append(catalogue,
			metricSpec{fmt.Sprintf("sail_device_icn_link%d_transmit_bytes_per_second", link), fmt.Sprintf("ICN link %d transmit rate in bytes per second.", link), types.Gauge, mibToBytes, viaGPM(tx)},
			metricSpec{fmt.Sprintf("sail_device_icn_link%d_receive_bytes_per_second", link), fmt.Sprintf("ICN link %d receive rate in bytes per second.", link), types.Gauge, mibToBytes, viaGPM(rx)},
		)
	}
}
