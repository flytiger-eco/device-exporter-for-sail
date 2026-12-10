/*
 * Copyright 2026 Zhejiang Runhe Cloud Intelligence Technology Co., Ltd.
 * SPDX-License-Identifier: Apache-2.0
 */

package server

import (
	"bytes"
	"fmt"
	"sort"
	"strings"

	dto "github.com/prometheus/client_model/go"
	"github.com/prometheus/common/expfmt"
	"google.golang.org/protobuf/proto"

	"github.com/flytiger-eco/device-exporter-for-sail/pkg/types"
)

// Render groups metrics into families and encodes the Prometheus text
// exposition. Families and labels are emitted in sorted order for stable
// output. It rejects series Prometheus would refuse: a duplicate name+labelset,
// an unknown metric type, or inconsistent type/help within one family.
func Render(metrics []types.Metric) ([]byte, error) {
	families := make(map[string]*dto.MetricFamily)
	var order []string
	seen := make(map[string]struct{}, len(metrics))
	for _, m := range metrics {
		mt, err := metricType(m)
		if err != nil {
			return nil, err
		}
		pairs := labelPairs(m.Labels)
		fp := seriesFingerprint(m.Name, pairs)
		if _, dup := seen[fp]; dup {
			return nil, fmt.Errorf("duplicate metric series %q with the same label set", m.Name)
		}
		seen[fp] = struct{}{}

		fam, ok := families[m.Name]
		if !ok {
			fam = &dto.MetricFamily{
				Name: proto.String(m.Name),
				Help: proto.String(m.Help),
				Type: mt.Enum(),
			}
			families[m.Name] = fam
			order = append(order, m.Name)
		} else if fam.GetType() != mt || fam.GetHelp() != m.Help {
			return nil, fmt.Errorf("inconsistent metric family %q: conflicting type or help", m.Name)
		}

		dm := &dto.Metric{Label: pairs}
		if mt == dto.MetricType_COUNTER {
			dm.Counter = &dto.Counter{Value: proto.Float64(m.Value)}
		} else {
			dm.Gauge = &dto.Gauge{Value: proto.Float64(m.Value)}
		}
		fam.Metric = append(fam.Metric, dm)
	}
	sort.Strings(order)

	var buf bytes.Buffer
	enc := expfmt.NewEncoder(&buf, expfmt.NewFormat(expfmt.TypeTextPlain))
	for _, name := range order {
		if err := enc.Encode(families[name]); err != nil {
			return nil, fmt.Errorf("encode metric family %s: %w", name, err)
		}
	}
	return buf.Bytes(), nil
}

// metricType maps the domain metric type to the exposition type, rejecting
// unknown types instead of silently coercing them to a gauge.
func metricType(m types.Metric) (dto.MetricType, error) {
	switch m.Type {
	case types.Gauge:
		return dto.MetricType_GAUGE, nil
	case types.Counter:
		return dto.MetricType_COUNTER, nil
	default:
		return 0, fmt.Errorf("metric %q: unknown type %q", m.Name, m.Type)
	}
}

// seriesFingerprint builds a collision-resistant key for a name+labelset from
// the already-sorted label pairs, so duplicate series are detected before
// encoding.
func seriesFingerprint(name string, pairs []*dto.LabelPair) string {
	var b strings.Builder
	b.WriteString(name)
	for _, p := range pairs {
		b.WriteByte(0)
		b.WriteString(p.GetName())
		b.WriteByte(0)
		b.WriteString(p.GetValue())
	}
	return b.String()
}

// labelPairs converts a label map to sorted dto.LabelPair slices.
func labelPairs(labels map[string]string) []*dto.LabelPair {
	keys := make([]string, 0, len(labels))
	for k := range labels {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	out := make([]*dto.LabelPair, 0, len(keys))
	for _, k := range keys {
		out = append(out, &dto.LabelPair{Name: proto.String(k), Value: proto.String(labels[k])})
	}
	return out
}
