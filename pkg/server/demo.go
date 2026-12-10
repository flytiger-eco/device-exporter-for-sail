/*
 * Copyright 2026 Zhejiang Runhe Cloud Intelligence Technology Co., Ltd.
 * SPDX-License-Identifier: Apache-2.0
 */

package server

import (
	"context"

	"github.com/flytiger-eco/device-exporter-for-sail/pkg/types"
)

// DemoRegistry builds a Registry backed by synthetic data so the exporter can
// run and be scraped without SAIL hardware or the native libraries. It is
// intended for local development, dashboard authoring and CI smoke tests; the
// values are illustrative, not measurements.
func DemoRegistry(hostname string) *Registry {
	return NewRegistry(Options{
		Hostname:         hostname,
		Devices:          demoDevices{hostname: hostname},
		Identity:         demoIdentity{hostname: hostname},
		Pods:             demoPods{},
		EnablePodMapping: true,
		EnableMIG:        false,
	})
}

var demoDeviceList = []types.Device{
	{Index: 0, UUID: "GPU-demo-0", Name: "SAIL-Demo", Minor: 0, PCIBusID: "00000000:01:00.0", NUMANode: 0},
	{Index: 1, UUID: "GPU-demo-1", Name: "SAIL-Demo", Minor: 1, PCIBusID: "00000000:02:00.0", NUMANode: 0},
}

type demoDevices struct{ hostname string }

func (d demoDevices) Devices() []types.Device { return demoDeviceList }

func (d demoDevices) Collect() ([]types.Metric, error) {
	var out []types.Metric
	for _, dev := range demoDeviceList {
		labels := map[string]string{
			"device": dev.UUID, "modelName": dev.Name, "hostname": d.hostname, "pci_bus_id": dev.PCIBusID,
		}
		add := func(name, help string, v float64, t types.MetricType) {
			l := make(map[string]string, len(labels))
			for k, val := range labels {
				l[k] = val
			}
			out = append(out, types.Metric{Name: name, Help: help, Type: t, Value: v, Labels: l})
		}
		add("sail_device_temperature_celsius", "Device temperature in degrees Celsius.", 55, types.Gauge)
		add("sail_device_power_usage_watts", "Device power draw in watts.", 72.5, types.Gauge)
		add("sail_device_utilization_percent", "Compute utilization as a percentage (0-100).", 35, types.Gauge)
		add("sail_device_memory_used_bytes", "Used framebuffer memory in bytes.", 4*1024*1024*1024, types.Gauge)
		add("sail_device_memory_total_bytes", "Total framebuffer memory in bytes.", 32*1024*1024*1024, types.Gauge)
		add("sail_device_sm_clock_mhz", "SM clock frequency in MHz.", 1410, types.Gauge)
		add("sail_device_energy_consumption_millijoules_total", "Total device energy consumption in millijoules.", 123456789, types.Counter)
	}
	return out, nil
}

type demoIdentity struct{ hostname string }

func (d demoIdentity) Devices() ([]types.Device, error) { return demoDeviceList, nil }

func (d demoIdentity) Collect() ([]types.Metric, error) {
	var out []types.Metric
	for _, dev := range demoDeviceList {
		out = append(out, types.Metric{
			Name: "sail_device_icn_links", Help: "Number of active ICN interconnect links.",
			Type: types.Gauge, Value: 4,
			Labels: map[string]string{"device": dev.UUID, "modelName": dev.Name, "hostname": d.hostname},
		})
	}
	return out, nil
}

type demoPods struct{}

func (demoPods) Map(context.Context, []types.Device) (map[string][]types.Pod, error) {
	return map[string][]types.Pod{
		"GPU-demo-0": {{Namespace: "demo", Name: "demo-workload", Container: "main", UID: "demo-uid-0"}},
	}, nil
}
