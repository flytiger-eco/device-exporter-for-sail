/*
 * Copyright 2026 Zhejiang Runhe Cloud Intelligence Technology Co., Ltd.
 * SPDX-License-Identifier: Apache-2.0
 */

// Package collector collects SAIL device telemetry (sail_device_*) through the
// SAIL management library (libhgml.so) via go-hgml. The native library
// is abstracted behind the Library/Device/GPM interfaces so the collection and
// unit-conversion logic is unit-testable without hardware.
//
// Metrics are defined once in a domain-grouped catalogue (catalogue.go); each
// spec reads from a per-device sample that batch-prefetches HGML field values
// and GPM profiling metrics. Unsupported queries degrade gracefully (the metric
// is skipped) rather than failing the scrape.
package collector

import (
	"errors"
	"fmt"
	"log/slog"
	"math"

	"github.com/flytiger-eco/device-exporter-for-sail/pkg/types"
)

// Collector samples device telemetry and renders it as sail_device_* metrics.
// It is safe for sequential use by one scrape goroutine; the server serializes
// scrapes.
type Collector struct {
	lib         Library
	gpm         GPM
	hostname    string
	devices     []Device
	identities  []types.Device
	initialized bool
}

// New returns a collector backed by the given library and profiler.
func New(lib Library, gpm GPM, hostname string) *Collector {
	return &Collector{lib: lib, gpm: gpm, hostname: hostname}
}

// NewHGML returns a collector backed by the production go-hgml library and GPM
// profiler (libhgml.so loaded via dlopen at runtime).
func NewHGML(hostname string) *Collector {
	return New(NewHGMLLibrary(), NewHGMLGPM(), hostname)
}

// Init initializes the library and enumerates the devices, caching their
// identity for label construction.
func (c *Collector) Init() error {
	if err := c.lib.Init(); err != nil {
		return err
	}
	n, err := c.lib.DeviceCount()
	if err != nil {
		return err
	}
	if n == 0 {
		return errors.New("no supported devices found")
	}
	// Reset so a re-Init does not append duplicates.
	c.devices = nil
	c.identities = nil
	seenUUID := make(map[string]bool)
	seenIndex := make(map[int]bool)
	for i := 0; i < n; i++ {
		dev, err := c.lib.DeviceByIndex(i)
		if err != nil {
			if cerr := c.closeDevices(); cerr != nil {
				slog.Warn("cleanup after device open failure", slog.String("err", cerr.Error()))
			}
			return err
		}
		id, err := identity(dev)
		if err != nil {
			// A device without a usable index/UUID cannot be attributed to
			// pods; skip it rather than emit telemetry under a wrong/empty label.
			slog.Warn("skip device with unusable identity", slog.Int("index", i), slog.String("err", err.Error()))
			if cerr := dev.Close(); cerr != nil {
				slog.Warn("close skipped device", slog.String("err", cerr.Error()))
			}
			continue
		}
		if seenUUID[id.UUID] || seenIndex[id.Index] {
			slog.Warn("skip duplicate device identity", slog.String("uuid", id.UUID), slog.Int("index", id.Index))
			if cerr := dev.Close(); cerr != nil {
				slog.Warn("close duplicate device", slog.String("err", cerr.Error()))
			}
			continue
		}
		seenUUID[id.UUID] = true
		seenIndex[id.Index] = true
		c.devices = append(c.devices, dev)
		c.identities = append(c.identities, id)
	}
	if len(c.devices) == 0 {
		return errors.New("no devices with a usable identity")
	}
	c.initialized = true
	return nil
}

// closeDevices releases per-device resources, aggregating any errors.
func (c *Collector) closeDevices() error {
	var errs []error
	for _, d := range c.devices {
		if err := d.Close(); err != nil {
			errs = append(errs, err)
		}
	}
	c.devices = nil
	c.identities = nil
	return errors.Join(errs...)
}

// identity builds a device's identity. Index and UUID are required (a device
// without them cannot be attributed to pods); minor/NUMA/name are best-effort.
func identity(dev Device) (types.Device, error) {
	d := types.Device{Minor: -1, NUMANode: -1}
	idx, err := dev.Index()
	if err != nil {
		return d, fmt.Errorf("index: %w", err)
	}
	d.Index = idx
	uuid, err := dev.UUID()
	if err != nil {
		return d, fmt.Errorf("uuid: %w", err)
	}
	if uuid == "" {
		return d, errors.New("uuid is empty")
	}
	d.UUID = uuid
	if v, err := dev.Name(); err == nil {
		d.Name = v
	}
	if v, err := dev.MinorNumber(); err == nil {
		d.Minor = int(v)
	}
	if v, err := dev.PCIBusID(); err == nil {
		d.PCIBusID = v
	}
	if v, err := dev.NUMANode(); err == nil {
		d.NUMANode = v
	}
	return d, nil
}

// Collect samples every device and converts the telemetry to metrics. A device
// that emits no telemetry is logged and counted; the scrape fails only when
// every device fails.
func (c *Collector) Collect() ([]types.Metric, error) {
	if !c.initialized {
		return nil, errors.New("collector is not initialized")
	}
	var out []types.Metric
	var failures int
	for i, dev := range c.devices {
		s := c.sampleDevice(dev)
		labels := c.identities[i].Labels(c.hostname)
		emitted := 0
		for _, spec := range catalogue {
			v, ok := spec.read(s)
			if !ok {
				continue
			}
			out = append(out, types.NewMetric(spec.name, spec.help, spec.typ, v*spec.scale, labels))
			emitted++
		}
		if info := deviceInfo(dev, labels); info != nil {
			out = append(out, *info)
			emitted++
		}
		if emitted == 0 {
			failures++
			slog.Warn("device produced no telemetry", slog.String("device", c.identities[i].UUID))
		}
	}
	if failures == len(c.devices) {
		return nil, fmt.Errorf("all %d devices failed to sample", failures)
	}
	// Node-level device count.
	out = append(out, types.NewMetric(
		"sail_device_count",
		"Number of SAIL devices on the node.",
		types.Gauge,
		float64(len(c.devices)),
		map[string]string{"hostname": c.hostname},
	))
	return out, nil
}

// deviceInfo builds the sail_device_info identity/capability metric (value 1,
// identity carried in labels). It is emitted only when at least one identity
// field is readable; unsupported fields are omitted rather than fabricated.
func deviceInfo(dev Device, base map[string]string) *types.Metric {
	labels := make(map[string]string, len(base)+4)
	for k, v := range base {
		labels[k] = v
	}
	got := false
	if v, err := dev.Serial(); err == nil && v != "" {
		labels["serial"] = v
		got = true
	}
	if v, err := dev.VbiosVersion(); err == nil && v != "" {
		labels["vbios_version"] = v
		got = true
	}
	if v, err := dev.Architecture(); err == nil {
		labels["architecture"] = fmt.Sprintf("%d", v)
		got = true
	}
	if mj, mn, err := dev.ComputeCapability(); err == nil {
		labels["compute_capability"] = fmt.Sprintf("%d.%d", mj, mn)
		got = true
	}
	if !got {
		return nil
	}
	m := types.NewMetric("sail_device_info",
		"Device identity and capability (value 1; serial, firmware, architecture and compute capability in labels).",
		types.Gauge, 1, labels)
	return &m
}

// sampleDevice batch-prefetches the HGML field values and GPM metrics for one
// device. Failed batches leave the corresponding source empty (those metrics
// are skipped), so a partial capability never fails the whole device.
func (c *Collector) sampleDevice(dev Device) *sample {
	s := &sample{dev: dev, fields: make(map[int]float64), gpm: make(map[uint32]float64)}
	stats, err := dev.ICNStats()
	s.icn, s.icnErr = stats, err
	if vals, err := dev.FieldValues(fieldIDs()); err == nil {
		for _, fv := range vals {
			if v, ok := decodeField(fv); ok {
				s.fields[int(fv.FieldID)] = v
			}
		}
	} else {
		slog.Debug("field values unavailable", slog.String("err", err.Error()))
	}
	if c.gpm != nil {
		if results, err := c.gpm.Metrics(dev.Handle(), gpmIDs()); err == nil {
			for _, r := range results {
				// The SDK reports NaN/Inf for unavailable metrics; skip them
				// rather than emit a value that breaks dashboards and alerts.
				if r.Err == nil && !math.IsNaN(r.Value) && !math.IsInf(r.Value, 0) {
					s.gpm[r.ID] = r.Value
				}
			}
		} else {
			slog.Debug("GPM metrics unavailable", slog.String("err", err.Error()))
		}
	}
	return s
}

// Devices returns the identity of the enumerated devices for the pod mapper
// and allocation collector.
func (c *Collector) Devices() []types.Device {
	return c.identities
}

// Close shuts the library down.
func (c *Collector) Close() error {
	if !c.initialized {
		return nil
	}
	c.initialized = false
	// Release per-device resources (XID event sets) and GPM samples before the
	// native library is shut down / unloaded; surface any release failures.
	var errs []error
	if err := c.closeDevices(); err != nil {
		errs = append(errs, err)
	}
	if c.gpm != nil {
		if err := c.gpm.Close(); err != nil {
			errs = append(errs, err)
		}
	}
	if err := c.lib.Shutdown(); err != nil {
		errs = append(errs, err)
	}
	return errors.Join(errs...)
}
