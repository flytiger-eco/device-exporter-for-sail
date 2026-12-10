/*
 * Copyright 2026 Zhejiang Runhe Cloud Intelligence Technology Co., Ltd.
 * SPDX-License-Identifier: Apache-2.0
 */

// Package server renders the exporter's Prometheus exposition and serves it
// over HTTP. The Registry orchestrates one scrape: device telemetry, identity
// and topology supplement, pod attribution, MIG instance metrics and allocation
// confirmation, then renders the combined metric set.
package server

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strconv"
	"sync/atomic"

	"github.com/flytiger-eco/device-exporter-for-sail/pkg/alloc"
	"github.com/flytiger-eco/device-exporter-for-sail/pkg/podmapper"
	"github.com/flytiger-eco/device-exporter-for-sail/pkg/types"
)

// DeviceSource produces whole-device telemetry and the device identity list.
type DeviceSource interface {
	Collect() ([]types.Metric, error)
	Devices() []types.Device
}

// IdentitySource supplements device identity (minor/NUMA) and topology metrics.
type IdentitySource interface {
	Devices() ([]types.Device, error)
	Collect() ([]types.Metric, error)
}

// PodMapper builds the device-ID → pods attribution table.
type PodMapper interface {
	Map(ctx context.Context, devices []types.Device) (map[string][]types.Pod, error)
}

// MIGSource produces MIG instance metrics and attribution fallback keys.
type MIGSource interface {
	Collect() ([]types.Metric, error)
	FallbackKeys() (map[string]string, error)
}

// Options configures a Registry. The source interfaces are the mock seam: tests
// inject fakes; production wires the concrete collectors.
type Options struct {
	Hostname         string
	Devices          DeviceSource
	Identity         IdentitySource
	Pods             PodMapper
	MIG              MIGSource
	EnablePodMapping bool
	EnableMIG        bool
}

// Readiness states for the required device-telemetry source.
const (
	deviceHealthUnknown int32 = iota // no scrape has run yet
	deviceHealthOK                   // last scrape's device telemetry succeeded
	deviceHealthFailed               // last scrape's device telemetry failed
)

// Registry orchestrates one scrape across the configured sources.
type Registry struct {
	// scrapeSem serializes scrapes. net/http serves each request in its own
	// goroutine, and the underlying collectors (notably the GPM profiler's
	// per-device sample state) are not safe for concurrent use; serializing
	// here keeps every scrape single-threaded end to end. A capacity-1 channel
	// (rather than a mutex) lets a queued scrape honor context cancellation.
	scrapeSem        chan struct{}
	hostname         string
	devices          DeviceSource
	identity         IdentitySource
	pods             PodMapper
	mig              MIGSource
	alloc            *alloc.Collector
	enablePodMapping bool
	enableMIG        bool
	// deviceHealth tracks the required device-telemetry source for readiness.
	deviceHealth atomic.Int32
}

// NewRegistry builds a Registry from the given options.
func NewRegistry(opts Options) *Registry {
	return &Registry{
		scrapeSem:        make(chan struct{}, 1),
		hostname:         opts.Hostname,
		devices:          opts.Devices,
		identity:         opts.Identity,
		pods:             opts.Pods,
		mig:              opts.MIG,
		alloc:            alloc.New(opts.Hostname),
		enablePodMapping: opts.EnablePodMapping,
		enableMIG:        opts.EnableMIG,
	}
}

// Ready reports whether the registry can currently serve device telemetry: the
// device source must be present and enumerable, and the most recent scrape (if
// any) must not have failed. It is a cheap cached check for the readiness probe.
func (r *Registry) Ready() bool {
	if r.devices == nil {
		return false
	}
	if r.deviceHealth.Load() == deviceHealthFailed {
		return false
	}
	return len(r.devices.Devices()) > 0
}

// Scrape collects and combines every metric source for one scrape. Device
// telemetry is required; the supplement, attribution and MIG sources degrade
// gracefully (logged) so a partial failure still exposes healthy devices. The
// context is honored before/after acquiring the scrape slot and between stages,
// so a canceled scrape stops promptly instead of running to completion.
func (r *Registry) Scrape(ctx context.Context) ([]types.Metric, error) {
	if r.devices == nil {
		return nil, errors.New("device source not configured")
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	select {
	case r.scrapeSem <- struct{}{}:
		defer func() { <-r.scrapeSem }()
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	deviceMetrics, err := r.devices.Collect()
	r.deviceHealth.Store(healthState(err))
	if err != nil {
		return nil, fmt.Errorf("device telemetry: %w", err)
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	devices := r.devices.Devices()

	if r.identity != nil {
		if idDevs, e := r.identity.Devices(); e == nil {
			devices = mergeIdentity(devices, idDevs)
		} else {
			slog.Warn("identity supplement failed", slog.String("err", e.Error()))
		}
	}
	deviceMetrics = enrichDeviceLabels(deviceMetrics, devices)

	var mapping map[string][]types.Pod
	valid := false
	if r.enablePodMapping && r.pods != nil {
		if m, e := r.pods.Map(ctx, devices); e == nil {
			mapping = m
			// Fail closed: if any device lacks a usable identity the mapping
			// cannot be trusted to attribute it, so allocation data is
			// "unknown", not "idle".
			valid = allDevicesIdentified(devices)
			if !valid {
				slog.Warn("device identity incomplete; allocation data marked unknown")
			}
		} else {
			slog.Warn("pod mapping failed; allocation data marked unknown", slog.String("err", e.Error()))
		}
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	var out []types.Metric
	out = append(out, podmapper.Enrich(deviceMetrics, mapping)...)

	if r.enableMIG && r.mig != nil {
		if migMetrics, e := r.mig.Collect(); e == nil {
			if keys, e := r.mig.FallbackKeys(); e == nil {
				mapping = mergeFallback(mapping, keys)
			}
			out = append(out, podmapper.Enrich(migMetrics, mapping)...)
		} else {
			slog.Warn("MIG collection failed", slog.String("err", e.Error()))
		}
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	if r.identity != nil {
		if topo, e := r.identity.Collect(); e == nil {
			out = append(out, podmapper.Enrich(topo, mapping)...)
		} else {
			slog.Warn("topology collection failed", slog.String("err", e.Error()))
		}
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	out = append(out, r.alloc.Collect(devices, mapping, valid)...)
	return out, nil
}

// healthState maps a device-telemetry error to a readiness state.
func healthState(err error) int32 {
	if err != nil {
		return deviceHealthFailed
	}
	return deviceHealthOK
}

// allDevicesIdentified reports whether every device has a usable, unambiguous
// identity (non-empty UUID, no duplicate UUID or index), so the pod mapping can
// be trusted to attribute each one.
func allDevicesIdentified(devices []types.Device) bool {
	seenUUID := make(map[string]struct{}, len(devices))
	seenIndex := make(map[int]struct{}, len(devices))
	for _, d := range devices {
		if d.UUID == "" {
			return false
		}
		if _, dup := seenUUID[d.UUID]; dup {
			return false
		}
		if _, dup := seenIndex[d.Index]; dup {
			return false
		}
		seenUUID[d.UUID] = struct{}{}
		seenIndex[d.Index] = struct{}{}
	}
	return true
}

// mergeIdentity fills minor/NUMA/PCI from the supplement into the telemetry
// device list, matched by UUID.
func mergeIdentity(devices, idDevs []types.Device) []types.Device {
	byUUID := make(map[string]types.Device, len(idDevs))
	for _, d := range idDevs {
		byUUID[d.UUID] = d
	}
	out := make([]types.Device, len(devices))
	for i, d := range devices {
		if id, ok := byUUID[d.UUID]; ok {
			if id.Minor >= 0 {
				d.Minor = id.Minor
			}
			if id.NUMANode >= 0 {
				d.NUMANode = id.NUMANode
			}
			if d.PCIBusID == "" {
				d.PCIBusID = id.PCIBusID
			}
		}
		out[i] = d
	}
	return out
}

// enrichDeviceLabels stamps minor and numa_node labels onto device metrics.
func enrichDeviceLabels(metrics []types.Metric, devices []types.Device) []types.Metric {
	byUUID := make(map[string]types.Device, len(devices))
	for _, d := range devices {
		byUUID[d.UUID] = d
	}
	for i := range metrics {
		d, ok := byUUID[metrics[i].Labels["device"]]
		if !ok {
			continue
		}
		if metrics[i].Labels == nil {
			metrics[i].Labels = make(map[string]string)
		}
		if d.Minor >= 0 {
			metrics[i].Labels["minor"] = strconv.Itoa(d.Minor)
		}
		if d.NUMANode >= 0 {
			metrics[i].Labels["numa_node"] = strconv.Itoa(d.NUMANode)
		}
	}
	return metrics
}

// mergeFallback copies pod attributions registered under a MIG synthetic key
// ("{parentIndex}-{sliceID}") onto the MIG UUID key, so MIG metrics attribute
// even when pod-resources uses the synthetic form.
func mergeFallback(mapping map[string][]types.Pod, keys map[string]string) map[string][]types.Pod {
	if mapping == nil {
		return nil
	}
	out := make(map[string][]types.Pod, len(mapping))
	for k, v := range mapping {
		out[k] = v
	}
	for migUUID, synthKey := range keys {
		if _, ok := out[migUUID]; ok {
			continue
		}
		if pods, ok := out[synthKey]; ok {
			out[migUUID] = pods
		}
	}
	return out
}
