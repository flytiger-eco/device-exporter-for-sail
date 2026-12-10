/*
 * Copyright 2026 Zhejiang Runhe Cloud Intelligence Technology Co., Ltd.
 * SPDX-License-Identifier: Apache-2.0
 */

// Package hgmlinfo supplements device telemetry with identity and topology
// sourced from the SAIL management library (libhgml.so) through
// go-hgml: the device minor number, NUMA affinity and ICN interconnect-link
// state, which the device-management telemetry client does not expose.
//
// The go-hgml surface is abstracted behind narrow library/device interfaces so
// the provider is unit-testable without libhgml.so or SAIL hardware.
package hgmlinfo

import (
	"fmt"

	"github.com/flytiger-eco/go-hgml/pkg/hgml"

	"github.com/flytiger-eco/device-exporter-for-sail/pkg/types"
)

// device is the narrow go-hgml device surface the provider needs. *hgml.Device
// satisfies it.
type device interface {
	Describe() (hgml.DeviceInfo, error)
	MinorNumber() (uint, error)
}

// library is the go-hgml library surface the provider needs.
type library interface {
	Devices() ([]device, error)
	Close() error
}

// hgmlAdapter adapts *hgml.Library to the library interface.
type hgmlAdapter struct {
	lib *hgml.Library
}

func (a *hgmlAdapter) Devices() ([]device, error) {
	devs, err := a.lib.Devices()
	if err != nil {
		return nil, err
	}
	out := make([]device, len(devs))
	for i, d := range devs {
		out[i] = d
	}
	return out, nil
}

func (a *hgmlAdapter) Close() error { return a.lib.Close() }

// Provider supplements device identity and topology from the SAIL management
// library. It is safe for sequential use by one scrape goroutine.
type Provider struct {
	lib      library
	hostname string
}

// New opens the SAIL management library and returns a provider. The hostname
// is stamped on topology metrics.
func New(hostname string) (*Provider, error) {
	lib, err := hgml.Open()
	if err != nil {
		return nil, fmt.Errorf("open management library: %w", err)
	}
	return &Provider{lib: &hgmlAdapter{lib: lib}, hostname: hostname}, nil
}

// newWithLibrary wraps an injected library for testing (the mock seam).
func newWithLibrary(lib library, hostname string) *Provider {
	return &Provider{lib: lib, hostname: hostname}
}

// entry is one device's supplemented identity plus ICN link state.
type entry struct {
	dev          types.Device
	icnActive    int
	icnTotal     int
	icnSupported bool
}

// enumerate snapshots every device's identity and ICN link state.
func (p *Provider) enumerate() ([]entry, error) {
	devs, err := p.lib.Devices()
	if err != nil {
		return nil, fmt.Errorf("enumerate devices: %w", err)
	}
	out := make([]entry, 0, len(devs))
	for _, d := range devs {
		info, err := d.Describe()
		if err != nil {
			return nil, fmt.Errorf("device describe: %w", err)
		}
		// Minor number is best-effort; -1 marks it unknown.
		minor := -1
		if m, merr := d.MinorNumber(); merr == nil {
			minor = int(m)
		}
		e := entry{
			dev: types.Device{
				Index:    info.Index,
				UUID:     info.UUID,
				Name:     info.Name,
				Minor:    minor,
				PCIBusID: info.PCI.BusID,
				NUMANode: info.NUMANode,
			},
		}
		// Distinguish "no ICN links" (query succeeded, empty) from "ICN status
		// unknown" (query unsupported): only the former may emit a zero gauge.
		e.icnSupported = true
		for _, u := range info.Unsupported {
			if u == "ICNLinks" {
				e.icnSupported = false
			}
		}
		for _, link := range info.ICNLinks {
			e.icnTotal++
			if link.Active {
				e.icnActive++
			}
		}
		out = append(out, e)
	}
	return out, nil
}

// Devices returns the supplemented identity of every device (minor number and
// NUMA node filled). The server merges these into the telemetry metrics by
// UUID.
func (p *Provider) Devices() ([]types.Device, error) {
	entries, err := p.enumerate()
	if err != nil {
		return nil, err
	}
	out := make([]types.Device, len(entries))
	for i, e := range entries {
		out[i] = e.dev
	}
	return out, nil
}

// Collect returns topology metrics (sail_device_icn_links) for every device.
func (p *Provider) Collect() ([]types.Metric, error) {
	entries, err := p.enumerate()
	if err != nil {
		return nil, err
	}
	out := make([]types.Metric, 0, len(entries))
	for _, e := range entries {
		if !e.icnSupported {
			// ICN link state could not be determined; skip rather than fabricate 0.
			continue
		}
		out = append(out, types.NewMetric(
			"sail_device_icn_links",
			"Number of active ICN interconnect links.",
			types.Gauge,
			float64(e.icnActive),
			e.dev.Labels(p.hostname),
		))
	}
	return out, nil
}

// Close releases the management library.
func (p *Provider) Close() error { return p.lib.Close() }
