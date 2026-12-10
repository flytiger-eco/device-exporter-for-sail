/*
 * Copyright 2026 Zhejiang Runhe Cloud Intelligence Technology Co., Ltd.
 * SPDX-License-Identifier: Apache-2.0
 */

package server

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/flytiger-eco/device-exporter-for-sail/pkg/types"
)

type fakeDevices struct {
	metrics []types.Metric
	devices []types.Device
	err     error
}

func (f fakeDevices) Collect() ([]types.Metric, error) { return f.metrics, f.err }
func (f fakeDevices) Devices() []types.Device          { return f.devices }

type fakeIdentity struct {
	devices []types.Device
	metrics []types.Metric
	err     error
}

func (f fakeIdentity) Devices() ([]types.Device, error) { return f.devices, f.err }
func (f fakeIdentity) Collect() ([]types.Metric, error) { return f.metrics, f.err }

type fakePods struct {
	mapping map[string][]types.Pod
	err     error
}

func (f fakePods) Map(context.Context, []types.Device) (map[string][]types.Pod, error) {
	return f.mapping, f.err
}

type fakeMIG struct {
	metrics []types.Metric
	keys    map[string]string
	err     error
}

func (f fakeMIG) Collect() ([]types.Metric, error)         { return f.metrics, f.err }
func (f fakeMIG) FallbackKeys() (map[string]string, error) { return f.keys, f.err }

func TestRegistryScrape(t *testing.T) {
	reg := NewRegistry(Options{
		Hostname: "node-1",
		Devices: fakeDevices{
			devices: []types.Device{{Index: 0, UUID: "GPU-0", Name: "SAIL-X"}},
			metrics: []types.Metric{
				{Name: "sail_device_temperature_celsius", Type: types.Gauge, Value: 55, Labels: map[string]string{"device": "GPU-0"}},
			},
		},
		Identity: fakeIdentity{
			devices: []types.Device{{Index: 0, UUID: "GPU-0", Minor: 5, NUMANode: 1}},
			metrics: []types.Metric{
				{Name: "sail_device_icn_links", Type: types.Gauge, Value: 4, Labels: map[string]string{"device": "GPU-0"}},
			},
		},
		Pods: fakePods{mapping: map[string][]types.Pod{
			"GPU-0": {{Namespace: "ns", Name: "p1", Container: "c1", UID: "u1"}},
		}},
		EnablePodMapping: true,
	})

	metrics, err := reg.Scrape(context.Background())
	require.NoError(t, err)

	byName := map[string]types.Metric{}
	for _, m := range metrics {
		byName[m.Name] = m
	}
	temp := byName["sail_device_temperature_celsius"]
	assert.Equal(t, "5", temp.Labels["minor"])
	assert.Equal(t, "1", temp.Labels["numa_node"])
	assert.Equal(t, "p1", temp.Labels["pod"])
	assert.Equal(t, "u1", temp.Labels["uid"])
	assert.Equal(t, 1.0, byName["sail_allocation_valid"].Value)
	assert.Equal(t, 1.0, byName["sail_allocated_devices"].Value)
	assert.Equal(t, 1.0, byName["sail_device_allocated"].Value)
	assert.Contains(t, byName, "sail_device_icn_links")
}

func TestRegistryScrapePodMappingFailure(t *testing.T) {
	reg := NewRegistry(Options{
		Hostname: "n",
		Devices: fakeDevices{
			devices: []types.Device{{Index: 0, UUID: "GPU-0"}},
			metrics: []types.Metric{{Name: "sail_device_temperature_celsius", Labels: map[string]string{"device": "GPU-0"}}},
		},
		Pods:             fakePods{err: errors.New("socket gone")},
		EnablePodMapping: true,
	})
	metrics, err := reg.Scrape(context.Background())
	require.NoError(t, err)
	for _, m := range metrics {
		if m.Name == "sail_allocation_valid" {
			assert.Equal(t, 0.0, m.Value)
		}
		assert.NotEqual(t, "sail_device_allocated", m.Name, "allocation quantities must be suppressed")
	}
}

func TestRegistryScrapeDeviceError(t *testing.T) {
	reg := NewRegistry(Options{Devices: fakeDevices{err: errors.New("boom")}})
	_, err := reg.Scrape(context.Background())
	require.Error(t, err)
}

func TestRegistryMIGFallback(t *testing.T) {
	reg := NewRegistry(Options{
		Hostname: "n",
		Devices:  fakeDevices{devices: []types.Device{{Index: 0, UUID: "GPU-0"}}},
		Pods: fakePods{mapping: map[string][]types.Pod{
			"0-3": {{Namespace: "ns", Name: "mig-pod", Container: "c"}},
		}},
		MIG: fakeMIG{
			metrics: []types.Metric{{Name: "sail_device_utilization_percent", Labels: map[string]string{"device": "MIG-abc", "mig_uuid": "MIG-abc"}}},
			keys:    map[string]string{"MIG-abc": "0-3"},
		},
		EnablePodMapping: true,
		EnableMIG:        true,
	})
	metrics, err := reg.Scrape(context.Background())
	require.NoError(t, err)
	for _, m := range metrics {
		if m.Name == "sail_device_utilization_percent" {
			assert.Equal(t, "mig-pod", m.Labels["pod"], "MIG fallback attribution must apply")
		}
	}
}

func TestRender(t *testing.T) {
	metrics := []types.Metric{
		{Name: "sail_device_temperature_celsius", Help: "Temp.", Type: types.Gauge, Value: 55, Labels: map[string]string{"device": "GPU-0"}},
		{Name: "sail_device_energy_consumption_millijoules_total", Help: "Energy.", Type: types.Counter, Value: 100, Labels: map[string]string{"device": "GPU-0"}},
	}
	body, err := Render(metrics)
	require.NoError(t, err)
	text := string(body)
	assert.Contains(t, text, "# TYPE sail_device_temperature_celsius gauge")
	assert.Contains(t, text, "# TYPE sail_device_energy_consumption_millijoules_total counter")
	assert.Contains(t, text, `sail_device_temperature_celsius{device="GPU-0"} 55`)
}

func TestHTTPMetrics(t *testing.T) {
	cfg := DefaultConfig()
	srv := New(cfg, DemoRegistry("demo"))
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()

	resp, err := http.Get(ts.URL + "/metrics")
	require.NoError(t, err)
	defer resp.Body.Close()
	require.Equal(t, http.StatusOK, resp.StatusCode)
	buf := make([]byte, 64*1024)
	n, _ := resp.Body.Read(buf)
	body := string(buf[:n])
	assert.Contains(t, body, "sail_device_")
	assert.Contains(t, body, "sail_allocation_valid")
	assert.Contains(t, body, "demo-workload")

	hresp, err := http.Get(ts.URL + "/healthz")
	require.NoError(t, err)
	defer hresp.Body.Close()
	assert.Equal(t, http.StatusOK, hresp.StatusCode)
}

func TestDemoRegistryScrape(t *testing.T) {
	metrics, err := DemoRegistry("demo").Scrape(context.Background())
	require.NoError(t, err)
	var hasSail, hasPod bool
	for _, m := range metrics {
		if strings.HasPrefix(m.Name, "sail_device_") {
			hasSail = true
		}
		if m.Labels["pod"] == "demo-workload" {
			hasPod = true
		}
	}
	assert.True(t, hasSail)
	assert.True(t, hasPod)
}

// statefulDevices is a DeviceSource whose non-atomic state would race if
// scrapes were not serialized by the Registry.
type statefulDevices struct {
	calls map[string]int
}

func (s *statefulDevices) Collect() ([]types.Metric, error) {
	s.calls["collect"]++ // deliberate non-atomic write: races without serialization
	return []types.Metric{
		{Name: "sail_device_temperature_celsius", Type: types.Gauge, Value: 30, Labels: map[string]string{"device": "GPU-0"}},
	}, nil
}
func (s *statefulDevices) Devices() []types.Device {
	return []types.Device{{Index: 0, UUID: "GPU-0", Name: "SAIL-X"}}
}

// TestConcurrentScrape runs overlapping scrapes under -race; the Registry must
// serialize them so the stateful source is never accessed concurrently.
func TestConcurrentScrape(t *testing.T) {
	reg := NewRegistry(Options{
		Hostname: "n",
		Devices:  &statefulDevices{calls: map[string]int{}},
	})
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := 0; j < 25; j++ {
				if _, err := reg.Scrape(context.Background()); err != nil {
					t.Errorf("scrape: %v", err)
					return
				}
			}
		}()
	}
	wg.Wait()
}

// TestFailClosedEmptyUUID verifies allocation validity is degraded when a
// device lacks a UUID (the mapping cannot attribute it).
func TestFailClosedEmptyUUID(t *testing.T) {
	reg := NewRegistry(Options{
		Hostname: "n",
		Devices: fakeDevices{
			devices: []types.Device{{Index: 0, UUID: ""}},
			metrics: []types.Metric{{Name: "sail_device_temperature_celsius", Labels: map[string]string{"device": ""}}},
		},
		Pods:             fakePods{mapping: map[string][]types.Pod{}},
		EnablePodMapping: true,
	})
	metrics, err := reg.Scrape(context.Background())
	require.NoError(t, err)
	for _, m := range metrics {
		if m.Name == "sail_allocation_valid" {
			assert.Equal(t, 0.0, m.Value, "empty UUID must degrade validity to unknown")
		}
		assert.NotEqual(t, "sail_device_allocated", m.Name)
	}
}

// blockingDevices is a DeviceSource whose Collect blocks until released, used
// to hold a scrape active while exercising cancellation/shutdown paths. It
// ignores the scrape context on purpose (a worst-case, non-interruptible
// collector), so the server must still bound shutdown via its deadline.
type blockingDevices struct {
	entered chan struct{}
	release chan struct{}
	once    sync.Once
	done    int32
}

func newBlockingDevices() *blockingDevices {
	return &blockingDevices{entered: make(chan struct{}), release: make(chan struct{})}
}

func (b *blockingDevices) Collect() ([]types.Metric, error) {
	b.once.Do(func() { close(b.entered) })
	<-b.release
	atomic.StoreInt32(&b.done, 1)
	return []types.Metric{
		{Name: "sail_device_temperature_celsius", Type: types.Gauge, Value: 30, Labels: map[string]string{"device": "GPU-0"}},
	}, nil
}

func (b *blockingDevices) Devices() []types.Device {
	return []types.Device{{Index: 0, UUID: "GPU-0"}}
}

// waitListenerAddr polls until Run has bound its listener and returns the
// concrete address (the config uses port 0).
func waitListenerAddr(t *testing.T, s *Server) string {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if ln := s.listener(); ln != nil {
			return ln.Addr().String()
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatal("server did not start listening")
	return ""
}

// TestRegistryScrapeCanceledContext is a regression test: an already-canceled
// context aborts the scrape before any source is touched.
func TestRegistryScrapeCanceledContext(t *testing.T) {
	reg := NewRegistry(Options{Devices: fakeDevices{devices: []types.Device{{Index: 0, UUID: "GPU-0"}}}})
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err := reg.Scrape(ctx)
	require.ErrorIs(t, err, context.Canceled)
}

// TestRegistryScrapeCanceledWhileQueued is a regression test: a scrape waiting
// for the serialized scrape slot honors cancellation instead of blocking until
// the active scrape finishes.
func TestRegistryScrapeCanceledWhileQueued(t *testing.T) {
	src := newBlockingDevices()
	reg := NewRegistry(Options{Devices: src})
	firstDone := make(chan error, 1)
	go func() { _, err := reg.Scrape(context.Background()); firstDone <- err }()
	<-src.entered // first scrape holds the slot

	ctx2, cancel2 := context.WithCancel(context.Background())
	secondDone := make(chan error, 1)
	go func() { _, err := reg.Scrape(ctx2); secondDone <- err }()
	time.Sleep(20 * time.Millisecond) // let the second scrape queue on the slot
	cancel2()

	select {
	case err := <-secondDone:
		require.ErrorIs(t, err, context.Canceled, "queued scrape must honor cancellation")
	case <-time.After(2 * time.Second):
		t.Fatal("queued scrape was not canceled")
	}
	close(src.release)
	require.NoError(t, <-firstDone)
}

// TestRunShutdownDeadline is a regression test: an active scrape that outlives
// the shutdown deadline must not keep Run blocked past that deadline.
func TestRunShutdownDeadline(t *testing.T) {
	src := newBlockingDevices()
	defer close(src.release)
	reg := NewRegistry(Options{Devices: src})
	cfg := DefaultConfig()
	cfg.Address = "127.0.0.1:0"
	s := New(cfg, reg)
	s.shutdownTimeout = 50 * time.Millisecond

	ctx, cancel := context.WithCancel(context.Background())
	runDone := make(chan error, 1)
	go func() { runDone <- s.Run(ctx) }()
	addr := waitListenerAddr(t, s)
	go func() {
		resp, err := http.Get("http://" + addr + "/metrics")
		if err == nil {
			_, _ = io.Copy(io.Discard, resp.Body)
			_ = resp.Body.Close()
		}
	}()
	<-src.entered // scrape active and (worst case) ignores cancellation

	start := time.Now()
	cancel() // trigger graceful shutdown
	select {
	case <-runDone:
		assert.Less(t, time.Since(start), 500*time.Millisecond,
			"Run must return within ~the shutdown deadline, not wait for the full scrape")
	case <-time.After(3 * time.Second):
		t.Fatal("Run ignored the shutdown deadline")
	}
}

// TestRunAcceptErrorDrainsInflight is a regression test: when the listener
// fails while a scrape is active, Run must still drain the in-flight handler
// before returning (so native cleanup never runs under an active scrape).
func TestRunAcceptErrorDrainsInflight(t *testing.T) {
	src := newBlockingDevices()
	reg := NewRegistry(Options{Devices: src})
	cfg := DefaultConfig()
	cfg.Address = "127.0.0.1:0"
	s := New(cfg, reg)
	runDone := make(chan error, 1)
	go func() { runDone <- s.Run(context.Background()) }()
	addr := waitListenerAddr(t, s)
	go func() {
		resp, err := http.Get("http://" + addr + "/metrics")
		if err == nil {
			_, _ = io.Copy(io.Discard, resp.Body)
			_ = resp.Body.Close()
		}
	}()
	<-src.entered // handler is active

	// Force an accept error by closing the raw listener (not a graceful Shutdown).
	require.NoError(t, s.listener().Close())

	// Run must wait for the active handler, not return immediately.
	select {
	case <-runDone:
		t.Fatal("Run returned before the in-flight handler drained")
	case <-time.After(50 * time.Millisecond):
	}

	close(src.release) // let the handler finish
	select {
	case err := <-runDone:
		require.Error(t, err, "the accept error should be surfaced")
	case <-time.After(3 * time.Second):
		t.Fatal("Run did not return after draining")
	}
	assert.Equal(t, int32(1), atomic.LoadInt32(&src.done), "handler must complete before Run returns")
}

// TestRenderDuplicateSeries is a regression test: Prometheus rejects a
// duplicate name+labelset, so Render must refuse it before encoding.
func TestRenderDuplicateSeries(t *testing.T) {
	metrics := []types.Metric{
		{Name: "m", Type: types.Gauge, Value: 1, Labels: map[string]string{"device": "GPU-0"}},
		{Name: "m", Type: types.Gauge, Value: 2, Labels: map[string]string{"device": "GPU-0"}},
	}
	_, err := Render(metrics)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "duplicate")
}

// TestRenderSameNameDifferentLabels verifies distinct label sets under one name
// are NOT treated as duplicates.
func TestRenderSameNameDifferentLabels(t *testing.T) {
	metrics := []types.Metric{
		{Name: "m", Type: types.Gauge, Value: 1, Labels: map[string]string{"device": "GPU-0"}},
		{Name: "m", Type: types.Gauge, Value: 2, Labels: map[string]string{"device": "GPU-1"}},
	}
	_, err := Render(metrics)
	require.NoError(t, err)
}

// TestRenderUnknownType is a regression test: an unknown metric type must be
// rejected, not silently coerced to a gauge.
func TestRenderUnknownType(t *testing.T) {
	_, err := Render([]types.Metric{{Name: "m", Type: types.MetricType("histogram"), Value: 1}})
	require.Error(t, err)
	_, err = Render([]types.Metric{{Name: "m", Value: 1}}) // empty type
	require.Error(t, err)
}

// TestRenderConflictingFamily is a regression test: one family must not mix
// types or help strings.
func TestRenderConflictingFamily(t *testing.T) {
	byType := []types.Metric{
		{Name: "m", Type: types.Gauge, Value: 1, Labels: map[string]string{"a": "1"}},
		{Name: "m", Type: types.Counter, Value: 2, Labels: map[string]string{"a": "2"}},
	}
	_, err := Render(byType)
	require.Error(t, err)

	byHelp := []types.Metric{
		{Name: "m", Help: "h1", Type: types.Gauge, Value: 1, Labels: map[string]string{"a": "1"}},
		{Name: "m", Help: "h2", Type: types.Gauge, Value: 2, Labels: map[string]string{"a": "2"}},
	}
	_, err = Render(byHelp)
	require.Error(t, err)
}

// TestRegistryReady is a regression test: readiness reflects device-source
// health, not just process liveness.
func TestRegistryReady(t *testing.T) {
	healthy := NewRegistry(Options{Devices: fakeDevices{devices: []types.Device{{Index: 0, UUID: "GPU-0"}}}})
	assert.True(t, healthy.Ready())

	assert.False(t, NewRegistry(Options{}).Ready(), "no device source -> not ready")
	assert.False(t, NewRegistry(Options{Devices: fakeDevices{}}).Ready(), "no devices -> not ready")

	failing := NewRegistry(Options{Devices: fakeDevices{
		devices: []types.Device{{Index: 0, UUID: "GPU-0"}},
		err:     errors.New("boom"),
	}})
	_, _ = failing.Scrape(context.Background())
	assert.False(t, failing.Ready(), "failed device telemetry -> not ready")
}

// TestHTTPReadiness is a regression test at the HTTP layer: /readyz reflects
// registry readiness while /healthz stays a lightweight liveness probe.
func TestHTTPReadiness(t *testing.T) {
	cfg := DefaultConfig()
	healthy := httptest.NewServer(New(cfg, DemoRegistry("demo")).Handler())
	defer healthy.Close()
	unready := httptest.NewServer(New(cfg, NewRegistry(Options{})).Handler())
	defer unready.Close()

	get := func(url string) int {
		resp, err := http.Get(url)
		require.NoError(t, err)
		defer resp.Body.Close()
		_, _ = io.Copy(io.Discard, resp.Body)
		return resp.StatusCode
	}
	assert.Equal(t, http.StatusOK, get(healthy.URL+"/readyz"))
	assert.Equal(t, http.StatusOK, get(healthy.URL+"/healthz"))
	assert.Equal(t, http.StatusServiceUnavailable, get(unready.URL+"/readyz"))
	assert.Equal(t, http.StatusOK, get(unready.URL+"/healthz"), "liveness stays OK even when not ready")
}

// TestScrapeConcurrencyBound is a regression test: scrapes beyond the bounded
// slots are shed with 503 instead of piling up unbounded waiters.
func TestScrapeConcurrencyBound(t *testing.T) {
	src := newBlockingDevices()
	reg := NewRegistry(Options{Devices: src})
	s := New(DefaultConfig(), reg)
	s.scrapeSlots = make(chan struct{}, 1) // admit exactly one scrape
	ts := httptest.NewServer(s.Handler())
	defer ts.Close()

	const n = 6
	statuses := make(chan int, n)
	for i := 0; i < n; i++ {
		go func() {
			resp, err := http.Get(ts.URL + "/metrics")
			if err != nil {
				statuses <- -1
				return
			}
			_, _ = io.Copy(io.Discard, resp.Body)
			_ = resp.Body.Close()
			statuses <- resp.StatusCode
		}()
	}
	<-src.entered // the admitted scrape holds the only slot
	// The other n-1 requests must be shed while the slot is held.
	for i := 0; i < n-1; i++ {
		select {
		case st := <-statuses:
			assert.Equal(t, http.StatusServiceUnavailable, st, "over-bound scrape must be shed with 503")
		case <-time.After(2 * time.Second):
			t.Fatal("timed out waiting for shed responses")
		}
	}
	close(src.release)
	select {
	case st := <-statuses:
		assert.Equal(t, http.StatusOK, st, "the admitted scrape completes")
	case <-time.After(2 * time.Second):
		t.Fatal("admitted scrape did not complete")
	}
}

// TestRegistryValidityRejectsDuplicateIdentity is a regression test: a
// duplicate device index or UUID makes attribution ambiguous, so allocation
// validity must fail closed to "unknown".
func TestRegistryValidityRejectsDuplicateIdentity(t *testing.T) {
	cases := [][]types.Device{
		{{Index: 0, UUID: "GPU-A"}, {Index: 0, UUID: "GPU-B"}}, // duplicate index
		{{Index: 0, UUID: "GPU-A"}, {Index: 1, UUID: "GPU-A"}}, // duplicate UUID
	}
	for _, devs := range cases {
		reg := NewRegistry(Options{
			Hostname:         "n",
			Devices:          fakeDevices{devices: devs},
			Pods:             fakePods{mapping: map[string][]types.Pod{}},
			EnablePodMapping: true,
		})
		metrics, err := reg.Scrape(context.Background())
		require.NoError(t, err)
		for _, m := range metrics {
			if m.Name == "sail_allocation_valid" {
				assert.Equal(t, 0.0, m.Value, "ambiguous identity must degrade validity to unknown")
			}
			assert.NotEqual(t, "sail_device_allocated", m.Name, "allocation quantities must be suppressed")
		}
	}
}
