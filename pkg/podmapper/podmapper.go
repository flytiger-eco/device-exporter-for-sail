/*
 * Copyright 2026 Zhejiang Runhe Cloud Intelligence Technology Co., Ltd.
 * SPDX-License-Identifier: Apache-2.0
 */

// Package podmapper attributes devices to the workloads holding them through
// the kubelet pod-resources API. It lists the devices each pod/container has
// been allocated and builds a device-ID → pods table, accepting both UUID-form
// and numeric-index device IDs (resolving indices through the device list).
//
// The pod-resources lister is an interface so the mapping logic is unit-testable
// without a kubelet socket. Pod UID enrichment is optional via a UIDResolver.
package podmapper

import (
	"context"
	"fmt"
	"log/slog"
	"strconv"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
	podresourcesapi "k8s.io/kubelet/pkg/apis/podresources/v1"

	"github.com/flytiger-eco/device-exporter-for-sail/pkg/types"
)

// DefaultResourceName is the device-plugin extended resource the open-source
// SAIL device plugin advertises. Override it to match the plugin on the node.
const DefaultResourceName = "t-head.cn/ppu"

// lister is the pod-resources listing surface (the mock seam).
type lister interface {
	List(ctx context.Context) (*podresourcesapi.ListPodResourcesResponse, error)
}

// UIDResolver optionally resolves a pod UID from its namespace/name (the
// pod-resources API does not carry UIDs). When nil, UID is left empty. The
// scrape context is passed through so resolution honors scrape cancellation.
type UIDResolver interface {
	PodUID(ctx context.Context, namespace, name string) (string, bool)
}

// socketLister dials the kubelet pod-resources unix socket per call, so a
// recreated socket is picked up without restarting the exporter.
type socketLister struct {
	socket  string
	timeout time.Duration
}

func (s *socketLister) List(ctx context.Context) (*podresourcesapi.ListPodResourcesResponse, error) {
	conn, err := grpc.NewClient("unix://"+s.socket,
		grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		return nil, fmt.Errorf("dial pod-resources socket %q: %w", s.socket, err)
	}
	defer func() { _ = conn.Close() }()
	cctx, cancel := context.WithTimeout(ctx, s.timeout)
	defer cancel()
	client := podresourcesapi.NewPodResourcesListerClient(conn)
	resp, err := client.List(cctx, &podresourcesapi.ListPodResourcesRequest{})
	if err != nil {
		return nil, fmt.Errorf("list pod resources: %w", err)
	}
	return resp, nil
}

// Mapper builds the device-ID → pods attribution table from pod-resources.
type Mapper struct {
	resourceName string
	lister       lister
	uidResolver  UIDResolver
}

// New returns a mapper reading the given kubelet pod-resources socket and
// matching the given device-plugin resource name.
func New(socket, resourceName string) *Mapper {
	if resourceName == "" {
		resourceName = DefaultResourceName
	}
	return &Mapper{
		resourceName: resourceName,
		lister:       &socketLister{socket: socket, timeout: 10 * time.Second},
	}
}

// WithUIDResolver attaches a pod UID resolver so attribution can stamp the uid
// label (the pod-resources API does not carry UIDs). Returns the mapper for
// chaining.
func (m *Mapper) WithUIDResolver(r UIDResolver) *Mapper {
	m.uidResolver = r
	return m
}

// newWithLister wraps an injected lister for testing (the mock seam).
func newWithLister(l lister, resourceName string, r UIDResolver) *Mapper {
	if resourceName == "" {
		resourceName = DefaultResourceName
	}
	return &Mapper{resourceName: resourceName, lister: l, uidResolver: r}
}

// Map lists pod-resources and returns the device-ID → pods table for the
// configured resource name. Keys are device UUIDs where resolvable, otherwise
// the raw device ID (for example a MIG UUID).
func (m *Mapper) Map(ctx context.Context, devices []types.Device) (map[string][]types.Pod, error) {
	resp, err := m.lister.List(ctx)
	if err != nil {
		return nil, err
	}
	indexToUUID := make(map[int]string, len(devices))
	uuidSet := make(map[string]struct{}, len(devices))
	seenIndex := make(map[int]struct{}, len(devices))
	for _, d := range devices {
		// A device without a UUID cannot be attributed; a duplicate index or
		// UUID makes numeric-ID resolution ambiguous. Keep the first occurrence
		// and skip the duplicate (logged) so a numeric pod-resources ID can never
		// silently resolve to the wrong device (last-writer-wins).
		if d.UUID == "" {
			slog.Warn("pod mapper: skip device without UUID", slog.Int("index", d.Index))
			continue
		}
		if _, dup := uuidSet[d.UUID]; dup {
			slog.Warn("pod mapper: skip duplicate device UUID", slog.String("uuid", d.UUID), slog.Int("index", d.Index))
			continue
		}
		if _, dup := seenIndex[d.Index]; dup {
			slog.Warn("pod mapper: skip duplicate device index", slog.Int("index", d.Index), slog.String("uuid", d.UUID))
			continue
		}
		seenIndex[d.Index] = struct{}{}
		indexToUUID[d.Index] = d.UUID
		uuidSet[d.UUID] = struct{}{}
	}

	out := make(map[string][]types.Pod)
	seen := make(map[string]struct{})
	for _, pod := range resp.GetPodResources() {
		for _, container := range pod.GetContainers() {
			for _, dev := range container.GetDevices() {
				if dev.GetResourceName() != m.resourceName {
					continue
				}
				info := types.Pod{
					Namespace: pod.GetNamespace(),
					Name:      pod.GetName(),
					Container: container.GetName(),
				}
				if m.uidResolver != nil {
					if uid, ok := m.uidResolver.PodUID(ctx, info.Namespace, info.Name); ok {
						info.UID = uid
					}
				}
				for _, deviceID := range dev.GetDeviceIds() {
					key := resolveKey(deviceID, indexToUUID, uuidSet)
					appendOnce(out, seen, key, info)
				}
			}
		}
	}
	return out, nil
}

// resolveKey maps a pod-resources device ID to the metric-layer device key:
// a known UUID passes through; a numeric index is resolved to its UUID; any
// other form (for example a MIG UUID) is kept verbatim.
func resolveKey(deviceID string, indexToUUID map[int]string, uuidSet map[string]struct{}) string {
	if _, ok := uuidSet[deviceID]; ok {
		return deviceID
	}
	if idx, err := strconv.Atoi(deviceID); err == nil {
		if uuid, ok := indexToUUID[idx]; ok {
			return uuid
		}
	}
	return deviceID
}

// appendOnce records info under key unless the same (key, namespace, pod,
// container) tuple was already recorded, collapsing repeat device IDs from a
// single allocation.
func appendOnce(out map[string][]types.Pod, seen map[string]struct{}, key string, info types.Pod) {
	dup := key + "\x00" + info.Namespace + "\x00" + info.Name + "\x00" + info.Container
	if _, ok := seen[dup]; ok {
		return
	}
	seen[dup] = struct{}{}
	out[key] = append(out[key], info)
}

// Enrich stamps pod attribution labels onto metrics whose device label matches
// the mapping. A device shared by multiple pods fans out into one metric per
// pod. Metrics that already carry a pod label are left untouched. The device
// label is read from "device", falling back to "mig_uuid" for MIG metrics.
func Enrich(metrics []types.Metric, mapping map[string][]types.Pod) []types.Metric {
	var out []types.Metric
	for _, metric := range metrics {
		key := metric.Labels["device"]
		if key == "" {
			key = metric.Labels["mig_uuid"]
		}
		pods := mapping[key]
		if len(pods) == 0 || metric.Labels["pod"] != "" {
			out = append(out, metric)
			continue
		}
		// Clone per owning pod so the input is never mutated and each row
		// starts from the original label set (no label leaks between pods).
		for _, p := range pods {
			dup := metric.Clone()
			stamp(&dup, p)
			out = append(out, dup)
		}
	}
	return out
}

func stamp(m *types.Metric, p types.Pod) {
	if m.Labels == nil {
		m.Labels = make(map[string]string)
	}
	m.Labels["namespace"] = p.Namespace
	m.Labels["pod"] = p.Name
	m.Labels["container"] = p.Container
	if p.UID != "" {
		m.Labels["uid"] = p.UID
	} else {
		delete(m.Labels, "uid")
	}
}
