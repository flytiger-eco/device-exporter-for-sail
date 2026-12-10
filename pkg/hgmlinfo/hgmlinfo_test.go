/*
 * Copyright 2026 Zhejiang Runhe Cloud Intelligence Technology Co., Ltd.
 * SPDX-License-Identifier: Apache-2.0
 */

package hgmlinfo

import (
	"errors"
	"testing"

	"github.com/flytiger-eco/go-hgml/pkg/hgml"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type fakeDevice struct {
	info     hgml.DeviceInfo
	minor    uint
	minorErr error
	descErr  error
}

func (d *fakeDevice) Describe() (hgml.DeviceInfo, error) { return d.info, d.descErr }
func (d *fakeDevice) MinorNumber() (uint, error)         { return d.minor, d.minorErr }

type fakeLibrary struct {
	devs   []device
	err    error
	closed bool
}

func (l *fakeLibrary) Devices() ([]device, error) { return l.devs, l.err }
func (l *fakeLibrary) Close() error               { l.closed = true; return nil }

func sampleDevice() *fakeDevice {
	return &fakeDevice{
		info: hgml.DeviceInfo{
			Index:    2,
			UUID:     "GPU-2",
			Name:     "ZW-M890L",
			PCI:      hgml.PCIInfo{BusID: "00000000:03:00.0"},
			NUMANode: 1,
			ICNLinks: []hgml.ICNLinkInfo{{Active: true}, {Active: false}, {Active: true}},
		},
		minor: 2,
	}
}

func TestDevices(t *testing.T) {
	lib := &fakeLibrary{devs: []device{sampleDevice()}}
	p := newWithLibrary(lib, "node-1")
	devs, err := p.Devices()
	require.NoError(t, err)
	require.Len(t, devs, 1)
	assert.Equal(t, 2, devs[0].Index)
	assert.Equal(t, "GPU-2", devs[0].UUID)
	assert.Equal(t, "ZW-M890L", devs[0].Name)
	assert.Equal(t, 2, devs[0].Minor)
	assert.Equal(t, "00000000:03:00.0", devs[0].PCIBusID)
	assert.Equal(t, 1, devs[0].NUMANode)
}

func TestCollectICNLinks(t *testing.T) {
	lib := &fakeLibrary{devs: []device{sampleDevice()}}
	p := newWithLibrary(lib, "node-1")
	metrics, err := p.Collect()
	require.NoError(t, err)
	require.Len(t, metrics, 1)
	m := metrics[0]
	assert.Equal(t, "sail_device_icn_links", m.Name)
	assert.Equal(t, float64(2), m.Value) // two active of three
	assert.Equal(t, "GPU-2", m.Labels["device"])
	assert.Equal(t, "2", m.Labels["minor"])
	assert.Equal(t, "node-1", m.Labels["hostname"])
}

func TestMinorUnknown(t *testing.T) {
	d := sampleDevice()
	d.minorErr = errors.New("not supported")
	p := newWithLibrary(&fakeLibrary{devs: []device{d}}, "n")
	devs, err := p.Devices()
	require.NoError(t, err)
	assert.Equal(t, -1, devs[0].Minor)

	metrics, err := p.Collect()
	require.NoError(t, err)
	_, hasMinor := metrics[0].Labels["minor"]
	assert.False(t, hasMinor, "unknown minor must be omitted from labels")
}

func TestEnumerateErrors(t *testing.T) {
	t.Run("library error", func(t *testing.T) {
		p := newWithLibrary(&fakeLibrary{err: errors.New("boom")}, "n")
		_, err := p.Devices()
		require.Error(t, err)
	})
	t.Run("describe error", func(t *testing.T) {
		d := sampleDevice()
		d.descErr = errors.New("device lost")
		p := newWithLibrary(&fakeLibrary{devs: []device{d}}, "n")
		_, err := p.Collect()
		require.Error(t, err)
	})
}

func TestClose(t *testing.T) {
	lib := &fakeLibrary{}
	p := newWithLibrary(lib, "n")
	require.NoError(t, p.Close())
	assert.True(t, lib.closed)
}
