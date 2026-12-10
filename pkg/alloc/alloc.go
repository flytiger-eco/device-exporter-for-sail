/*
 * Copyright 2026 Zhejiang Runhe Cloud Intelligence Technology Co., Ltd.
 * SPDX-License-Identifier: Apache-2.0
 */

// Package alloc derives SAIL allocation-confirmation metrics (sail_*) from the
// pod-attribution mapping. It reports whether allocation data is trustworthy
// this scrape and, only when it is, which devices are held by workloads.
//
// Fail-closed contract: when the mapping cannot be confirmed (valid=false),
// sail_allocation_valid is 0 and no allocation quantity is emitted. Downstream
// automation (for example idle reclaim) MUST require validity 1 — "unknown" is
// never equivalent to "idle".
package alloc

import (
	"github.com/flytiger-eco/device-exporter-for-sail/pkg/types"
)

// Collector builds sail_* allocation metrics. It is stateless and safe for
// sequential use by one scrape goroutine.
type Collector struct {
	hostname string
}

// New returns an allocation collector stamping the given hostname label.
func New(hostname string) *Collector { return &Collector{hostname: hostname} }

// Collect builds the allocation metrics for one scrape.
//
//   - devices is the enumerated device identity list.
//   - mapping is the device-ID → pods table from the pod mapper.
//   - valid reports whether the mapping was confirmed this scrape (the pod
//     mapper succeeded). When false, allocation quantities are suppressed.
func (c *Collector) Collect(devices []types.Device, mapping map[string][]types.Pod, valid bool) []types.Metric {
	validValue := 0.0
	if valid {
		validValue = 1.0
	}
	out := []types.Metric{
		{
			Name:   "sail_allocation_valid",
			Help:   "Whether SAIL pod-attribution/allocation data is confirmed valid this scrape (1) or unknown (0).",
			Type:   types.Gauge,
			Value:  validValue,
			Labels: map[string]string{"hostname": c.hostname},
		},
	}
	if !valid {
		// Fail closed: never leak an allocation quantity while data is unknown.
		return out
	}

	allocated := 0
	for _, d := range devices {
		value := 0.0
		if len(mapping[d.UUID]) > 0 {
			value = 1.0
			allocated++
		}
		out = append(out, types.NewMetric(
			"sail_device_allocated",
			"Whether the device is held by at least one pod (1) or not (0); emitted only when allocation data is valid.",
			types.Gauge,
			value,
			d.Labels(c.hostname),
		))
	}
	out = append(out, types.NewMetric(
		"sail_allocated_devices",
		"Number of devices with a confirmed pod allocation; emitted only when allocation data is valid.",
		types.Gauge,
		float64(allocated),
		map[string]string{"hostname": c.hostname},
	))
	return out
}
