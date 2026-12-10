# Metric catalogue

Complete set of metrics exported by `device-exporter-for-sail`. All names use the
`sail_` prefix; device telemetry is `sail_device_<name>_<unit>` with the unit encoded
in the name (`bytes`, `watts`, `celsius`, `mhz`, `millijoules`, `percent`,
`bytes_per_second`; counters end in `_total`). Clocks are MHz, energy is millijoules
and utilization/hit-rate gauges are percentages in 0-100 — deliberate exceptions to
strict Prometheus base units.

The authoritative live set is always the exposition endpoint:

```bash
curl -s localhost:9400/metrics
```

A metric is emitted only when the device/firmware supports the underlying read;
unsupported reads are skipped (never fabricated). Profiling (GPM) metrics additionally
require exclusive GPM access — see the README "Profiling (GPM) metrics" note.

## Device telemetry (`sail_device_*`)

### Clocks (MHz)

| Metric | Type | Meaning |
|---|---|---|
| `sail_device_sm_clock_mhz` | gauge | SM clock frequency in MHz. |
| `sail_device_memory_clock_mhz` | gauge | Memory clock frequency in MHz. |
| `sail_device_video_clock_mhz` | gauge | Video clock frequency in MHz. |
| `sail_device_application_sm_clock_mhz` | gauge | Application SM clock frequency in MHz. |
| `sail_device_application_memory_clock_mhz` | gauge | Application memory clock frequency in MHz. |
| `sail_device_max_sm_clock_mhz` | gauge | Maximum SM clock frequency in MHz. |
| `sail_device_max_memory_clock_mhz` | gauge | Maximum memory clock frequency in MHz. |
| `sail_device_max_video_clock_mhz` | gauge | Maximum video clock frequency in MHz. |
| `sail_device_clocks_event_reasons` | gauge | Bitmask of current clock-event reasons. |

### Temperature (degrees Celsius)

| Metric | Type | Meaning |
|---|---|---|
| `sail_device_temperature_celsius` | gauge | Device temperature in degrees Celsius. |
| `sail_device_memory_temperature_celsius` | gauge | Memory temperature in degrees Celsius. |
| `sail_device_max_operating_temperature_celsius` | gauge | Device maximum operating temperature in degrees Celsius. |
| `sail_device_memory_max_operating_temperature_celsius` | gauge | Memory maximum operating temperature in degrees Celsius. |
| `sail_device_slowdown_temperature_celsius` | gauge | Device slowdown temperature threshold in degrees Celsius. |
| `sail_device_shutdown_temperature_celsius` | gauge | Device shutdown temperature threshold in degrees Celsius. |

### Power (watts) and energy (millijoules)

| Metric | Type | Meaning |
|---|---|---|
| `sail_device_power_usage_watts` | gauge | Device power draw in watts. |
| `sail_device_power_usage_instant_watts` | gauge | Instantaneous device power draw in watts. |
| `sail_device_power_management_limit_watts` | gauge | Configured power management limit in watts. |
| `sail_device_power_management_limit_default_watts` | gauge | Default power management limit in watts. |
| `sail_device_enforced_power_limit_watts` | gauge | Enforced power limit in watts. |
| `sail_device_power_management_limit_min_watts` | gauge | Minimum power management limit in watts. |
| `sail_device_power_management_limit_max_watts` | gauge | Maximum power management limit in watts. |
| `sail_device_energy_consumption_millijoules_total` | counter | Total device energy consumption in millijoules since the driver was loaded. |

### Utilization (percent)

| Metric | Type | Meaning |
|---|---|---|
| `sail_device_utilization_percent` | gauge | Compute utilization as a percentage (0-100). |
| `sail_device_memory_utilization_percent` | gauge | Memory-bandwidth utilization as a percentage (0-100). |
| `sail_device_encoder_utilization_percent` | gauge | Encoder utilization as a percentage (0-100). |
| `sail_device_decoder_utilization_percent` | gauge | Decoder utilization as a percentage (0-100). |

### PCIe link state

| Metric | Type | Meaning |
|---|---|---|
| `sail_device_pcie_link_generation` | gauge | Current PCIe link generation. |
| `sail_device_pcie_link_width` | gauge | Current PCIe link width. |
| `sail_device_pcie_max_link_generation` | gauge | Maximum PCIe link generation. |
| `sail_device_pcie_max_link_width` | gauge | Maximum PCIe link width. |

### Framebuffer memory (bytes)

| Metric | Type | Meaning |
|---|---|---|
| `sail_device_memory_total_bytes` | gauge | Total framebuffer memory in bytes. |
| `sail_device_memory_free_bytes` | gauge | Free framebuffer memory in bytes. |
| `sail_device_memory_used_bytes` | gauge | Used framebuffer memory in bytes. |
| `sail_device_bar1_total_bytes` | gauge | Total BAR1 (CPU-visible device) memory in bytes. |
| `sail_device_bar1_free_bytes` | gauge | Free BAR1 memory in bytes. |
| `sail_device_bar1_used_bytes` | gauge | Used BAR1 memory in bytes. |

### Device capability and usage

| Metric | Type | Meaning |
|---|---|---|
| `sail_device_core_count` | gauge | Number of device compute cores. |
| `sail_device_memory_bus_width_bits` | gauge | Memory bus width in bits. |
| `sail_device_compute_mode` | gauge | Compute mode (0 default, 1 exclusive-thread, 2 prohibited, 3 exclusive-process). |
| `sail_device_compute_running_processes` | gauge | Number of compute processes currently running on the device. |
| `sail_device_info` | gauge | Device identity/capability (value 1); `serial`, `vbios_version`, `architecture`, `compute_capability` in labels. |

Whole-device framebuffer/BAR1 memory gauges are floored to whole MiB to match the
management library's integer-MiB reporting (each field truncated
independently, so total/free/used need not sum exactly). MIG-instance memory
gauges (same metric names, distinguished by the `mig_uuid` label) report exact
bytes from the management library and are not floored.

### ECC mode and counters

| Metric | Type | Meaning |
|---|---|---|
| `sail_device_ecc_mode_current` | gauge | Current ECC mode (0 disabled, 1 enabled). |
| `sail_device_ecc_mode_pending` | gauge | Pending ECC mode (0 disabled, 1 enabled). |
| `sail_device_ecc_single_bit_volatile_total` | counter | Total single-bit volatile ECC errors. |
| `sail_device_ecc_double_bit_volatile_total` | counter | Total double-bit volatile ECC errors. |
| `sail_device_ecc_single_bit_aggregate_total` | counter | Total single-bit aggregate ECC errors. |
| `sail_device_ecc_double_bit_aggregate_total` | counter | Total double-bit aggregate ECC errors. |
| `sail_device_ecc_single_bit_volatile_device_total` | counter | Total single-bit volatile device ECC errors. |
| `sail_device_ecc_double_bit_volatile_device_total` | counter | Total double-bit volatile device ECC errors. |
| `sail_device_ecc_single_bit_aggregate_device_total` | counter | Total single-bit aggregate device ECC errors. |
| `sail_device_ecc_double_bit_aggregate_device_total` | counter | Total double-bit aggregate device ECC errors. |

### Retired pages and row remapping

| Metric | Type | Meaning |
|---|---|---|
| `sail_device_retired_single_bit_errors_total` | counter | Total pages retired due to single-bit errors. |
| `sail_device_retired_double_bit_errors_total` | counter | Total pages retired due to double-bit errors. |
| `sail_device_retired_pending` | gauge | Whether page retirement is pending (1) or not (0). |
| `sail_device_correctable_remapped_rows_total` | counter | Total rows remapped for correctable errors. |
| `sail_device_uncorrectable_remapped_rows_total` | counter | Total rows remapped for uncorrectable errors. |
| `sail_device_row_remap_pending` | gauge | Whether row remapping is pending (1) or not (0). |
| `sail_device_row_remap_failure` | gauge | Whether row remapping has failed (1) or not (0). |

### Profiling activity ratios (0-1 -> percent)

| Metric | Type | Meaning |
|---|---|---|
| `sail_device_sm_utilization_percent` | gauge | Fraction of cycles an SM has at least one warp assigned, as a percentage (0-100). |
| `sail_device_sm_occupancy_percent` | gauge | Fraction of the maximum warps resident on an SM, as a percentage (0-100). |
| `sail_device_tensor_pipe_utilization_percent` | gauge | Fraction of cycles the tensor pipe is active, as a percentage (0-100). |
| `sail_device_dram_utilization_percent` | gauge | Fraction of cycles the device memory interface is active, as a percentage (0-100). |
| `sail_device_integer_pipe_utilization_percent` | gauge | Fraction of cycles the integer pipe is active, as a percentage (0-100). |

### SAIL cache hit-rate ratios (0-1 -> percent)

| Metric | Type | Meaning |
|---|---|---|
| `sail_device_ksd_cache_hit_rate_percent` | gauge | KSD cache hit rate as a percentage (0-100). |
| `sail_device_kvd_cache_hit_rate_percent` | gauge | KVD cache hit rate as a percentage (0-100). |
| `sail_device_l2_cache_hit_rate_percent` | gauge | L2 cache hit rate as a percentage (0-100). |

### PCIe and ICN throughput (bytes per second)

GPM-derived; skipped when GPM capture is unavailable (see the README GPM note).

| Metric | Type | Meaning |
|---|---|---|
| `sail_device_pcie_transmit_bytes_per_second` | gauge | Rate of data transmitted over the PCIe bus in bytes per second. |
| `sail_device_pcie_receive_bytes_per_second` | gauge | Rate of data received over the PCIe bus in bytes per second. |
| `sail_device_icn_transmit_bytes_per_second` | gauge | Rate of data transmitted over the ICN interconnect in bytes per second. |
| `sail_device_icn_receive_bytes_per_second` | gauge | Rate of data received over the ICN interconnect in bytes per second. |
| `sail_device_icn_link0_transmit_bytes_per_second` | gauge | ICN link 0 transmit rate in bytes per second. |
| `sail_device_icn_link0_receive_bytes_per_second` | gauge | ICN link 0 receive rate in bytes per second. |
| `sail_device_icn_link1_transmit_bytes_per_second` | gauge | ICN link 1 transmit rate in bytes per second. |
| `sail_device_icn_link1_receive_bytes_per_second` | gauge | ICN link 1 receive rate in bytes per second. |
| `sail_device_icn_link2_transmit_bytes_per_second` | gauge | ICN link 2 transmit rate in bytes per second. |
| `sail_device_icn_link2_receive_bytes_per_second` | gauge | ICN link 2 receive rate in bytes per second. |
| `sail_device_icn_link3_transmit_bytes_per_second` | gauge | ICN link 3 transmit rate in bytes per second. |
| `sail_device_icn_link3_receive_bytes_per_second` | gauge | ICN link 3 receive rate in bytes per second. |
| `sail_device_icn_link4_transmit_bytes_per_second` | gauge | ICN link 4 transmit rate in bytes per second. |
| `sail_device_icn_link4_receive_bytes_per_second` | gauge | ICN link 4 receive rate in bytes per second. |
| `sail_device_icn_link5_transmit_bytes_per_second` | gauge | ICN link 5 transmit rate in bytes per second. |
| `sail_device_icn_link5_receive_bytes_per_second` | gauge | ICN link 5 receive rate in bytes per second. |
| `sail_device_icn_link6_transmit_bytes_per_second` | gauge | ICN link 6 transmit rate in bytes per second. |
| `sail_device_icn_link6_receive_bytes_per_second` | gauge | ICN link 6 receive rate in bytes per second. |
| `sail_device_icn_link7_transmit_bytes_per_second` | gauge | ICN link 7 transmit rate in bytes per second. |
| `sail_device_icn_link7_receive_bytes_per_second` | gauge | ICN link 7 receive rate in bytes per second. |
| `sail_device_icn_link8_transmit_bytes_per_second` | gauge | ICN link 8 transmit rate in bytes per second. |
| `sail_device_icn_link8_receive_bytes_per_second` | gauge | ICN link 8 receive rate in bytes per second. |
| `sail_device_icn_link9_transmit_bytes_per_second` | gauge | ICN link 9 transmit rate in bytes per second. |
| `sail_device_icn_link9_receive_bytes_per_second` | gauge | ICN link 9 receive rate in bytes per second. |
| `sail_device_icn_link10_transmit_bytes_per_second` | gauge | ICN link 10 transmit rate in bytes per second. |
| `sail_device_icn_link10_receive_bytes_per_second` | gauge | ICN link 10 receive rate in bytes per second. |
| `sail_device_icn_link11_transmit_bytes_per_second` | gauge | ICN link 11 transmit rate in bytes per second. |
| `sail_device_icn_link11_receive_bytes_per_second` | gauge | ICN link 11 receive rate in bytes per second. |
| `sail_device_icn_link12_transmit_bytes_per_second` | gauge | ICN link 12 transmit rate in bytes per second. |
| `sail_device_icn_link12_receive_bytes_per_second` | gauge | ICN link 12 receive rate in bytes per second. |
| `sail_device_icn_link13_transmit_bytes_per_second` | gauge | ICN link 13 transmit rate in bytes per second. |
| `sail_device_icn_link13_receive_bytes_per_second` | gauge | ICN link 13 receive rate in bytes per second. |
| `sail_device_icn_link14_transmit_bytes_per_second` | gauge | ICN link 14 transmit rate in bytes per second. |
| `sail_device_icn_link14_receive_bytes_per_second` | gauge | ICN link 14 receive rate in bytes per second. |
| `sail_device_icn_link15_transmit_bytes_per_second` | gauge | ICN link 15 transmit rate in bytes per second. |
| `sail_device_icn_link15_receive_bytes_per_second` | gauge | ICN link 15 receive rate in bytes per second. |
| `sail_device_icn_link16_transmit_bytes_per_second` | gauge | ICN link 16 transmit rate in bytes per second. |
| `sail_device_icn_link16_receive_bytes_per_second` | gauge | ICN link 16 receive rate in bytes per second. |
| `sail_device_icn_link17_transmit_bytes_per_second` | gauge | ICN link 17 transmit rate in bytes per second. |
| `sail_device_icn_link17_receive_bytes_per_second` | gauge | ICN link 17 receive rate in bytes per second. |

### ICN aggregate counters (summed across links)

| Metric | Type | Meaning |
|---|---|---|
| `sail_device_icn_transmit_packets_total` | counter | Total packets transmitted over the ICN interconnect. |
| `sail_device_icn_receive_packets_total` | counter | Total packets received over the ICN interconnect. |
| `sail_device_icn_transmit_bytes_total` | counter | Total bytes transmitted over the ICN interconnect. |
| `sail_device_icn_receive_bytes_total` | counter | Total bytes received over the ICN interconnect. |
| `sail_device_icn_errors_total` | counter | Total ICN packet errors summed over the present links (TX plus RX packet error counters). |
| `sail_device_icn_effective_errors_total` | counter | Total data-affecting ICN errors (received packet errors). |
| `sail_device_icn_link_recovery_total` | counter | Total ICN link recovery events. |
| `sail_device_icn_links` | gauge | Number of active ICN interconnect links (topology; skipped when link state is unsupported). |
| `sail_device_icn_effective_ber` | gauge | ICN effective bit error rate (data-affecting errors per bit). |
| `sail_device_icn_transmit_packets_per_second` | gauge | ICN transmit packet rate. |
| `sail_device_icn_receive_packets_per_second` | gauge | ICN receive packet rate. |
| `sail_device_icn_bandwidth_total_bytes_per_second` | gauge | Total ICN interconnect bandwidth (transmit + receive) in bytes per second. |
| `sail_device_health_overall` | gauge | Overall device health (1 healthy, 0 degraded), computed from volatile ECC and current thermal signals. |
| `sail_device_xid_errors` | gauge | Last critical driver error (XID) code, 0 when none. |

### Performance state, fan, PCIe replay / throughput

| Metric | Type | Meaning |
|---|---|---|
| `sail_device_performance_state` | gauge | Device performance state (0-15; 0 is highest). |
| `sail_device_fan_speed_percent` | gauge | Device fan speed as a percentage (0-100). |
| `sail_device_pcie_replay_total` | counter | Total PCIe replay events. |
| `sail_device_pcie_transmit_throughput_bytes_per_second` | gauge | PCIe transmit throughput in bytes per second (typed accessor, independent of GPM). |
| `sail_device_pcie_receive_throughput_bytes_per_second` | gauge | PCIe receive throughput in bytes per second (typed accessor, independent of GPM). |

### Per-location ECC counters (L1/L2/register/texture)

| Metric | Type | Meaning |
|---|---|---|
| `sail_device_ecc_single_bit_volatile_l1_total` | counter | L1 cache single-bit volatile ECC errors. |
| `sail_device_ecc_double_bit_volatile_l1_total` | counter | L1 cache double-bit volatile ECC errors. |
| `sail_device_ecc_single_bit_aggregate_l1_total` | counter | L1 cache single-bit aggregate ECC errors. |
| `sail_device_ecc_double_bit_aggregate_l1_total` | counter | L1 cache double-bit aggregate ECC errors. |
| `sail_device_ecc_single_bit_volatile_l2_total` | counter | L2 cache single-bit volatile ECC errors. |
| `sail_device_ecc_double_bit_volatile_l2_total` | counter | L2 cache double-bit volatile ECC errors. |
| `sail_device_ecc_single_bit_aggregate_l2_total` | counter | L2 cache single-bit aggregate ECC errors. |
| `sail_device_ecc_double_bit_aggregate_l2_total` | counter | L2 cache double-bit aggregate ECC errors. |
| `sail_device_ecc_single_bit_volatile_register_total` | counter | Register file single-bit volatile ECC errors. |
| `sail_device_ecc_double_bit_volatile_register_total` | counter | Register file double-bit volatile ECC errors. |
| `sail_device_ecc_single_bit_aggregate_register_total` | counter | Register file single-bit aggregate ECC errors. |
| `sail_device_ecc_double_bit_aggregate_register_total` | counter | Register file double-bit aggregate ECC errors. |
| `sail_device_ecc_single_bit_volatile_texture_total` | counter | Texture memory single-bit volatile ECC errors. |
| `sail_device_ecc_double_bit_volatile_texture_total` | counter | Texture memory double-bit volatile ECC errors. |
| `sail_device_ecc_single_bit_aggregate_texture_total` | counter | Texture memory single-bit aggregate ECC errors. |
| `sail_device_ecc_double_bit_aggregate_texture_total` | counter | Texture memory double-bit aggregate ECC errors. |

### Throttling violation durations

| Metric | Type | Meaning |
|---|---|---|
| `sail_device_power_violation_seconds_total` | counter | Throttling duration due to power constraints. |
| `sail_device_thermal_violation_seconds_total` | counter | Throttling duration due to thermal constraints. |
| `sail_device_sync_boost_violation_seconds_total` | counter | Throttling duration due to sync-boost constraints. |
| `sail_device_board_limit_violation_seconds_total` | counter | Throttling duration due to board limit constraints. |
| `sail_device_low_utilization_violation_seconds_total` | counter | Throttling duration due to low utilization constraints. |
| `sail_device_reliability_violation_seconds_total` | counter | Throttling duration due to reliability constraints. |

### Aggregated ICN FEC correction counts

| Metric | Type | Meaning |
|---|---|---|
| `sail_device_icn_aggr_fec_total` | counter | Aggregated ICN FEC error-correction counts. |

## Allocation confirmation (`sail_*`)

Fail-closed: quantities are emitted only when `sail_allocation_valid` is 1.

| Metric | Type | Meaning |
|---|---|---|
| `sail_allocation_valid` | gauge | Allocation data confirmed this scrape (1) or unknown (0) |
| `sail_device_allocated` | gauge | Device held by at least one pod (1) or not (0); only when valid |
| `sail_allocated_devices` | gauge | Number of devices with confirmed allocation; only when valid |

## Node-level

| Metric | Type | Meaning |
|---|---|---|
| `sail_device_count` | gauge | Number of SAIL devices enumerated on the node |

## MIG instances

When MIG is enabled, each MIG instance reports the same `sail_device_*` vocabulary
as a whole device, with additional `mig_uuid`, `mig_profile` and `gpu_instance_id` labels.
