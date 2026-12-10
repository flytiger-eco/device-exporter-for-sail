/*
 * Copyright 2026 Zhejiang Runhe Cloud Intelligence Technology Co., Ltd.
 * SPDX-License-Identifier: Apache-2.0
 */

package server

import (
	"os"
)

// Defaults for the exporter configuration.
const (
	DefaultAddress            = ":9400"
	DefaultTelemetryPath      = "/metrics"
	DefaultPodResourcesSocket = "/var/lib/kubelet/pod-resources/kubelet.sock"
	DefaultLogLevel           = "info"
)

// Config holds the exporter configuration. Every field has an environment
// counterpart applied by the command layer.
type Config struct {
	// Address is the HTTP listen address.
	Address string
	// TelemetryPath is the metrics exposition path.
	TelemetryPath string
	// PodResourcesSocket is the kubelet pod-resources unix socket path.
	PodResourcesSocket string
	// ResourceName is the device-plugin resource name matched in pod-resources.
	ResourceName string
	// EnablePodMapping stamps pod/namespace/container/uid labels.
	EnablePodMapping bool
	// EnableMIG collects MIG instance metrics.
	EnableMIG bool
	// Hostname is the value of the hostname label.
	Hostname string
	// LogLevel is the log level (debug/info/warn/error).
	LogLevel string
	// Demo runs the server with synthetic data (no hardware required).
	Demo bool
}

// DefaultConfig returns the configuration defaults, with the hostname resolved
// from the OS.
func DefaultConfig() Config {
	host, err := os.Hostname()
	if err != nil {
		host = "localhost"
	}
	return Config{
		Address:            DefaultAddress,
		TelemetryPath:      DefaultTelemetryPath,
		PodResourcesSocket: DefaultPodResourcesSocket,
		ResourceName:       "t-head.cn/ppu",
		EnablePodMapping:   true,
		EnableMIG:          true,
		Hostname:           host,
		LogLevel:           DefaultLogLevel,
	}
}
