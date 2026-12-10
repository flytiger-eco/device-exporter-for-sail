/*
 * Copyright 2026 Zhejiang Runhe Cloud Intelligence Technology Co., Ltd.
 * SPDX-License-Identifier: Apache-2.0
 */

package collector

import (
	"math"

	"github.com/flytiger-eco/go-hgml/abi"
)

// HGML field-value wire types (hgmlValueType_t).
const (
	valueTypeDouble           uint32 = 0
	valueTypeUnsignedInt      uint32 = 1
	valueTypeUnsignedLong     uint32 = 2
	valueTypeUnsignedLongLong uint32 = 3
	valueTypeSignedLongLong   uint32 = 4
	valueTypeSignedInt        uint32 = 5
)

// Blank/sentinel values reported when a field has no valid data. The int32 /
// int64 / uint64 blanks and the four consecutive codes above each (not-found,
// not-supported, not-permissioned) are treated as absent.
const (
	blankInt32   int64   = 0x7FFFFFF0
	blankInt64   int64   = 0x7FFFFFFFFFFFFFF0
	blankUint64  uint64  = 0xFFFFFFFFFFFFFFF0
	blankUint32  uint64  = 0xFFFFFFF0
	blankFloat64 float64 = 140737488355328.0
	sentinelSpan int64   = 4
)

// decodeField extracts a numeric field value, reporting false for absent
// (blank/error) data so the metric is skipped rather than rendered as a
// misleading sentinel.
func decodeField(fv abi.FieldValue) (float64, bool) {
	if fv.Return != abi.OK {
		return 0, false
	}
	switch fv.ValueType {
	case valueTypeDouble:
		v := fv.Value.DVal
		if math.IsNaN(v) || math.IsInf(v, 0) || blankFloat(v) {
			return 0, false
		}
		return v, true
	case valueTypeUnsignedInt:
		v := uint64(fv.Value.UIVal)
		if v >= blankUint32 && v < blankUint32+uint64(sentinelSpan) {
			return 0, false
		}
		return float64(v), true
	case valueTypeUnsignedLong:
		v := fv.Value.UlVal
		if v >= blankUint64 && v < blankUint64+uint64(sentinelSpan) {
			return 0, false
		}
		return float64(v), true
	case valueTypeUnsignedLongLong:
		v := fv.Value.UllVal
		if v >= blankUint64 && v < blankUint64+uint64(sentinelSpan) {
			return 0, false
		}
		return float64(v), true
	case valueTypeSignedLongLong:
		v := fv.Value.SllVal
		if blankInt(v) {
			return 0, false
		}
		return float64(v), true
	case valueTypeSignedInt:
		v := int64(fv.Value.SiVal)
		if v >= blankInt32 && v < blankInt32+sentinelSpan {
			return 0, false
		}
		return float64(v), true
	default:
		return 0, false
	}
}

func blankInt(v int64) bool {
	return (v >= blankInt32 && v < blankInt32+sentinelSpan) ||
		(v >= blankInt64 && v < blankInt64+sentinelSpan)
}

func blankFloat(v float64) bool {
	return v >= blankFloat64 && v < blankFloat64+float64(sentinelSpan)
}

// decodeCounter extracts an unsigned 64-bit counter exactly, without a float64
// round-trip (which would lose precision above 2^53). It rejects blank
// sentinels and non-ULL value types.
func decodeCounter(fv abi.FieldValue) (uint64, bool) {
	if fv.Return != abi.OK || fv.ValueType != valueTypeUnsignedLongLong {
		return 0, false
	}
	v := fv.Value.UllVal
	if v >= blankUint64 && v < blankUint64+uint64(sentinelSpan) {
		return 0, false
	}
	return v, true
}
