/*
 * Copyright 2026 Zhejiang Runhe Cloud Intelligence Technology Co., Ltd.
 * SPDX-License-Identifier: Apache-2.0
 */

// Package mig collects per-MIG-instance telemetry and provides the attribution
// fallback keys that let the pod mapper match MIG allocations. MIG instances
// are enumerated through the SAIL management library (go-hgml); each instance
// reports the same sail_device_* telemetry vocabulary as a whole device, plus
// mig_uuid / mig_profile / gpu_instance_id labels.
//
// The go-hgml surface is abstracted behind narrow interfaces so the collector
// is unit-testable without hardware.
package mig

import (
	"fmt"
	"strconv"

	"github.com/flytiger-eco/go-hgml/pkg/hgml"

	"github.com/flytiger-eco/device-exporter-for-sail/pkg/types"
)

// migInstance is the narrow go-hgml MIG-device surface the collector needs.
// *hgml.Device satisfies it.
type migInstance interface {
	UUID() (string, error)
	SliceID() (uint, error)
	Describe() (hgml.DeviceInfo, error)
	Metrics() (hgml.Metrics, error)
}

// parentDevice is a whole device that may host MIG instances.
type parentDevice interface {
	Index() (int, error)
	Describe() (hgml.DeviceInfo, error)
	MIGMode() (current, pending hgml.MIGMode, err error)
	MIGDevices() ([]migInstance, error)
}

// library is the go-hgml library surface the collector needs.
type library interface {
	Devices() ([]parentDevice, error)
	Close() error
}

// hgmlParent adapts *hgml.Device to parentDevice.
type hgmlParent struct{ d *hgml.Device }

func (p hgmlParent) Index() (int, error)                { return p.d.Index() }
func (p hgmlParent) Describe() (hgml.DeviceInfo, error) { return p.d.Describe() }
func (p hgmlParent) MIGMode() (hgml.MIGMode, hgml.MIGMode, error) {
	return p.d.MIGMode()
}
func (p hgmlParent) MIGDevices() ([]migInstance, error) {
	devs, err := p.d.MIGDevices()
	if err != nil {
		return nil, err
	}
	out := make([]migInstance, len(devs))
	for i, d := range devs {
		out[i] = d
	}
	return out, nil
}

// hgmlLibrary adapts *hgml.Library to library.
type hgmlLibrary struct{ lib *hgml.Library }

func (a hgmlLibrary) Devices() ([]parentDevice, error) {
	devs, err := a.lib.Devices()
	if err != nil {
		return nil, err
	}
	out := make([]parentDevice, len(devs))
	for i, d := range devs {
		out[i] = hgmlParent{d}
	}
	return out, nil
}
func (a hgmlLibrary) Close() error { return a.lib.Close() }

// Collector collects MIG instance telemetry.
type Collector struct {
	lib      library
	hostname string
}

// New opens the SAIL management library and returns a MIG collector.
func New(hostname string) (*Collector, error) {
	lib, err := hgml.Open()
	if err != nil {
		return nil, fmt.Errorf("open management library: %w", err)
	}
	return &Collector{lib: hgmlLibrary{lib}, hostname: hostname}, nil
}

// newWithLibrary wraps an injected library for testing (the mock seam).
func newWithLibrary(lib library, hostname string) *Collector {
	return &Collector{lib: lib, hostname: hostname}
}

// entry is one MIG instance's identity and telemetry sample.
type entry struct {
	parentIndex int
	parentModel string
	uuid        string
	sliceID     uint
	profile     string
	metrics     hgml.Metrics
}

// enumerate walks every MIG-enabled device and samples its instances.
func (c *Collector) enumerate() ([]entry, error) {
	devs, err := c.lib.Devices()
	if err != nil {
		return nil, fmt.Errorf("enumerate devices: %w", err)
	}
	var out []entry
	for _, d := range devs {
		current, _, err := d.MIGMode()
		if err != nil {
			// Only a degradable status (no MIG capability) means non-MIG; a
			// transient/hard failure (device lost, timeout, ...) must not be
			// silently treated as non-MIG, which would drop MIG telemetry.
			if code, ok := hgml.StatusOf(err); ok && (code == hgml.NotSupported || code == hgml.InvalidArgument || code == hgml.FunctionNotFound) {
				continue
			}
			return nil, fmt.Errorf("mig mode: %w", err)
		}
		if current != hgml.MIGEnabled {
			continue
		}
		parentInfo, err := d.Describe()
		if err != nil {
			return nil, fmt.Errorf("parent describe: %w", err)
		}
		idx, err := d.Index()
		if err != nil {
			return nil, fmt.Errorf("parent index: %w", err)
		}
		instances, err := d.MIGDevices()
		if err != nil {
			return nil, fmt.Errorf("enumerate MIG instances: %w", err)
		}
		for _, inst := range instances {
			uuid, err := inst.UUID()
			if err != nil {
				return nil, fmt.Errorf("MIG UUID: %w", err)
			}
			sliceID, err := inst.SliceID()
			if err != nil {
				return nil, fmt.Errorf("MIG slice ID: %w", err)
			}
			info, err := inst.Describe()
			if err != nil {
				return nil, fmt.Errorf("MIG describe: %w", err)
			}
			m, err := inst.Metrics()
			if err != nil {
				return nil, fmt.Errorf("MIG metrics: %w", err)
			}
			out = append(out, entry{
				parentIndex: idx,
				parentModel: parentInfo.Name,
				uuid:        uuid,
				sliceID:     sliceID,
				profile:     info.Name,
				metrics:     m,
			})
		}
	}
	return out, nil
}

// Collect returns sail_device_* telemetry metrics for every MIG instance.
func (c *Collector) Collect() ([]types.Metric, error) {
	entries, err := c.enumerate()
	if err != nil {
		return nil, err
	}
	var out []types.Metric
	for _, e := range entries {
		base := types.Device{UUID: e.uuid, Name: e.parentModel, Minor: -1, NUMANode: -1}
		labels := base.Labels(c.hostname)
		labels["mig_uuid"] = e.uuid
		labels["mig_profile"] = e.profile
		labels["gpu_instance_id"] = strconv.FormatUint(uint64(e.sliceID), 10)
		m := e.metrics
		// Skip telemetry the library reported as unsupported rather than
		// emitting a misleading zero (mirrors the whole-device collector).
		unsupported := make(map[string]bool, len(m.Unsupported))
		for _, u := range m.Unsupported {
			unsupported[u] = true
		}
		add := func(name, help string, value float64, src string) {
			if unsupported[src] {
				return
			}
			out = append(out, types.NewMetric(name, help, types.Gauge, value, labels))
		}
		add("sail_device_utilization_percent", "Compute utilization as a percentage (0-100).", float64(m.Usage.Compute), "Usage")
		add("sail_device_memory_utilization_percent", "Memory-bandwidth utilization as a percentage (0-100).", float64(m.Usage.Memory), "Usage")
		add("sail_device_memory_used_bytes", "Used framebuffer memory in bytes.", float64(m.Memory.Used), "Memory")
		add("sail_device_memory_total_bytes", "Total framebuffer memory in bytes.", float64(m.Memory.Total), "Memory")
		add("sail_device_memory_free_bytes", "Free framebuffer memory in bytes.", float64(m.Memory.Free), "Memory")
		add("sail_device_power_usage_watts", "Device power draw in watts.", float64(m.PowerUsage)/1000.0, "PowerUsage")
		add("sail_device_temperature_celsius", "Device temperature in degrees Celsius.", float64(m.Temperature), "Temperature")
		add("sail_device_sm_clock_mhz", "SM clock frequency in MHz.", float64(m.Clocks.SM), "Clocks.SM")
		add("sail_device_memory_clock_mhz", "Memory clock frequency in MHz.", float64(m.Clocks.Memory), "Clocks.Memory")
		add("sail_device_pcie_transmit_bytes_per_second", "Rate of data transmitted over the PCIe bus in bytes per second.", float64(m.PCIe.Tx)*1024.0, "PCIe.Tx")
		add("sail_device_pcie_receive_bytes_per_second", "Rate of data received over the PCIe bus in bytes per second.", float64(m.PCIe.Rx)*1024.0, "PCIe.Rx")
	}
	return out, nil
}

// FallbackKeys maps each MIG UUID to the synthetic "{parentIndex}-{sliceID}"
// key some device plugins register in pod-resources, so attribution works even
// when the MIG UUID itself is not the registered device ID.
func (c *Collector) FallbackKeys() (map[string]string, error) {
	entries, err := c.enumerate()
	if err != nil {
		return nil, err
	}
	out := make(map[string]string, len(entries))
	for _, e := range entries {
		out[e.uuid] = fmt.Sprintf("%d-%d", e.parentIndex, e.sliceID)
	}
	return out, nil
}

// Close releases the management library.
func (c *Collector) Close() error { return c.lib.Close() }
