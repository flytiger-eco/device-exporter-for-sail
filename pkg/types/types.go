/*
 * Copyright 2026 Zhejiang Runhe Cloud Intelligence Technology Co., Ltd.
 * SPDX-License-Identifier: Apache-2.0
 */

// Package types holds the shared metric and device model used by the
// collector, the identity/topology supplement, the pod mapper and the server.
package types

import "strconv"

// MetricType is the Prometheus metric type.
type MetricType string

const (
	// Gauge is a Prometheus gauge.
	Gauge MetricType = "gauge"
	// Counter is a Prometheus counter.
	Counter MetricType = "counter"
)

// Metric is one rendered Prometheus sample: a named, typed value with a label
// set. Producers (collectors, mappers) build Metrics; the server groups them
// into metric families and renders the text exposition.
type Metric struct {
	// Name is the fully-qualified metric name (sail_device_* or sail_*).
	Name string
	// Help is the metric help string.
	Help string
	// Type is the Prometheus metric type.
	Type MetricType
	// Value is the sample value.
	Value float64
	// Labels is the label set; never nil after construction by producers.
	Labels map[string]string
}

// Clone returns a deep copy of the metric so attribution can fan out one
// sample per owning pod without aliasing the label map.
func (m Metric) Clone() Metric {
	out := m
	out.Labels = make(map[string]string, len(m.Labels))
	for k, v := range m.Labels {
		out.Labels[k] = v
	}
	return out
}

// Device is the identity of one whole SAIL device, merged from the telemetry
// client and the management-library supplement.
type Device struct {
	// Index is the device enumeration index.
	Index int
	// UUID is the device UUID.
	UUID string
	// Name is the device model name.
	Name string
	// Minor is the device minor number; -1 when unknown.
	Minor int
	// PCIBusID is the PCI bus ID of the device.
	PCIBusID string
	// NUMANode is the NUMA node of the device; -1 when unknown.
	NUMANode int
}

// Pod identifies the workload holding a device.
type Pod struct {
	// Namespace is the pod namespace.
	Namespace string
	// Name is the pod name.
	Name string
	// Container is the container name within the pod.
	Container string
	// UID is the pod UID; empty when not resolved.
	UID string
}

// Common device label keys.
const (
	LabelDevice    = "device"
	LabelModelName = "modelName"
	LabelHostname  = "hostname"
	LabelMinor     = "minor"
	LabelPCIBusID  = "pci_bus_id"
	LabelNUMANode  = "numa_node"
)

// Labels builds the common device label set stamped on every device metric.
// Unknown minor/NUMA (-1) and empty PCI bus ID are omitted so absent identity
// never renders as a misleading "-1" label.
func (d Device) Labels(hostname string) map[string]string {
	labels := map[string]string{
		LabelDevice:    d.UUID,
		LabelModelName: d.Name,
		LabelHostname:  hostname,
	}
	if d.Minor >= 0 {
		labels[LabelMinor] = strconv.Itoa(d.Minor)
	}
	if d.PCIBusID != "" {
		labels[LabelPCIBusID] = d.PCIBusID
	}
	if d.NUMANode >= 0 {
		labels[LabelNUMANode] = strconv.Itoa(d.NUMANode)
	}
	return labels
}

// NewMetric constructs a Metric with the given name/help/type/value and a copy
// of the label set, so callers can reuse a base label map across metrics
// without aliasing.
func NewMetric(name, help string, typ MetricType, value float64, labels map[string]string) Metric {
	return Metric{
		Name:   name,
		Help:   help,
		Type:   typ,
		Value:  value,
		Labels: cloneLabels(labels),
	}
}

func cloneLabels(in map[string]string) map[string]string {
	out := make(map[string]string, len(in))
	for k, v := range in {
		out[k] = v
	}
	return out
}
