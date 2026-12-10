/*
 * Copyright 2026 Zhejiang Runhe Cloud Intelligence Technology Co., Ltd.
 * SPDX-License-Identifier: Apache-2.0
 */

// Command device-exporter-for-sail is a Prometheus exporter for SAIL
// accelerators.
package main

import (
	"context"
	"flag"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"strings"
	"syscall"

	"github.com/flytiger-eco/go-hgml/abi"

	"github.com/flytiger-eco/device-exporter-for-sail/pkg/collector"
	"github.com/flytiger-eco/device-exporter-for-sail/pkg/hgmlinfo"
	"github.com/flytiger-eco/device-exporter-for-sail/pkg/mig"
	"github.com/flytiger-eco/device-exporter-for-sail/pkg/podmapper"
	"github.com/flytiger-eco/device-exporter-for-sail/pkg/server"
)

func main() {
	if err := run(); err != nil {
		slog.Error("exporter failed", slog.String("err", err.Error()))
		os.Exit(1)
	}
}

func run() error {
	cfg := server.DefaultConfig()
	applyEnv(&cfg)
	bindFlags(&cfg)
	flag.Parse()

	setupLogging(cfg.LogLevel)

	registry, cleanup, err := buildRegistry(cfg)
	if err != nil {
		return fmt.Errorf("startup: %w", err)
	}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	srv := server.New(cfg, registry)
	// Only free/unload native resources once every scrape has drained; if the
	// shutdown deadline expired with a scrape still active, skip native cleanup
	// (process exit reclaims it) rather than free state under a live scrape.
	defer func() {
		if srv.Drained() {
			cleanup()
		} else {
			slog.Warn("scrape still active at shutdown deadline; skipping native cleanup")
		}
	}()
	slog.Info("starting exporter",
		slog.String("address", cfg.Address),
		slog.String("path", cfg.TelemetryPath),
		slog.Bool("demo", cfg.Demo))
	return srv.Run(ctx)
}

// bindFlags registers the command-line flags, defaulting to the current
// (env-overridden) config values so an explicit flag wins over the env.
func bindFlags(cfg *server.Config) {
	flag.StringVar(&cfg.Address, "address", cfg.Address, "HTTP listen address")
	flag.StringVar(&cfg.TelemetryPath, "telemetry-path", cfg.TelemetryPath, "metrics exposition path")
	flag.StringVar(&cfg.PodResourcesSocket, "pod-resources-socket", cfg.PodResourcesSocket, "kubelet pod-resources socket")
	flag.StringVar(&cfg.ResourceName, "resource-name", cfg.ResourceName, "device-plugin resource name to match")
	flag.BoolVar(&cfg.EnablePodMapping, "enable-pod-mapping", cfg.EnablePodMapping, "stamp pod attribution labels")
	flag.BoolVar(&cfg.EnableMIG, "enable-mig", cfg.EnableMIG, "collect MIG instance metrics")
	flag.StringVar(&cfg.Hostname, "hostname", cfg.Hostname, "hostname label value")
	flag.StringVar(&cfg.LogLevel, "log-level", cfg.LogLevel, "log level (debug/info/warn/error)")
	flag.BoolVar(&cfg.Demo, "demo", cfg.Demo, "run with synthetic data (no hardware required)")
}

// applyEnv overrides config defaults from environment variables.
func applyEnv(cfg *server.Config) {
	envStr("EXPORTER_ADDRESS", &cfg.Address)
	envStr("EXPORTER_TELEMETRY_PATH", &cfg.TelemetryPath)
	envStr("EXPORTER_POD_RESOURCES_SOCKET", &cfg.PodResourcesSocket)
	envStr("EXPORTER_RESOURCE_NAME", &cfg.ResourceName)
	envStr("EXPORTER_HOSTNAME", &cfg.Hostname)
	envStr("EXPORTER_LOG_LEVEL", &cfg.LogLevel)
	envBool("EXPORTER_ENABLE_POD_MAPPING", &cfg.EnablePodMapping)
	envBool("EXPORTER_ENABLE_MIG", &cfg.EnableMIG)
	envBool("EXPORTER_DEMO", &cfg.Demo)
}

func envStr(key string, dst *string) {
	if v := os.Getenv(key); v != "" {
		*dst = v
	}
}

func envBool(key string, dst *bool) {
	if v := os.Getenv(key); v != "" {
		switch strings.ToLower(v) {
		case "1", "true", "yes", "on":
			*dst = true
		case "0", "false", "no", "off":
			*dst = false
		}
	}
}

func setupLogging(level string) {
	var l slog.Level
	switch strings.ToLower(level) {
	case "debug":
		l = slog.LevelDebug
	case "warn":
		l = slog.LevelWarn
	case "error":
		l = slog.LevelError
	default:
		l = slog.LevelInfo
	}
	slog.SetDefault(slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: l})))
}

// buildRegistry wires the concrete collectors (or the demo registry) and
// returns a cleanup function releasing them.
func buildRegistry(cfg server.Config) (*server.Registry, func(), error) {
	if cfg.Demo {
		return server.DemoRegistry(cfg.Hostname), func() {}, nil
	}

	col := collector.NewHGML(cfg.Hostname)
	if err := col.Init(); err != nil {
		return nil, nil, fmt.Errorf("init device collector: %w", err)
	}

	mapper := podmapper.New(cfg.PodResourcesSocket, cfg.ResourceName)
	if cfg.EnablePodMapping {
		if resolver, err := podmapper.NewKubeUIDResolver(); err == nil {
			mapper.WithUIDResolver(resolver)
		} else {
			slog.Warn("pod UID resolver unavailable; uid label will be omitted", slog.String("err", err.Error()))
		}
	}

	opts := server.Options{
		Hostname:         cfg.Hostname,
		Devices:          col,
		Pods:             mapper,
		EnablePodMapping: cfg.EnablePodMapping,
		EnableMIG:        cfg.EnableMIG,
	}
	// Cleanup runs in reverse order; the raw-ABI collector is appended last so
	// it closes FIRST, freeing GPM samples / event sets before the product
	// library sessions (identity/MIG) unload libhgml.
	var cleanups []func()

	if id, err := hgmlinfo.New(cfg.Hostname); err == nil {
		opts.Identity = id
		cleanups = append(cleanups, func() {
			if err := id.Close(); err != nil {
				slog.Warn("identity close", slog.String("err", err.Error()))
			}
		})
	} else {
		slog.Warn("identity supplement unavailable", slog.String("err", err.Error()))
	}

	if cfg.EnableMIG {
		if m, err := mig.New(cfg.Hostname); err == nil {
			opts.MIG = m
			cleanups = append(cleanups, func() {
				if err := m.Close(); err != nil {
					slog.Warn("mig close", slog.String("err", err.Error()))
				}
			})
		} else {
			slog.Warn("MIG collection unavailable", slog.String("err", err.Error()))
		}
	}
	cleanups = append(cleanups, func() {
		if err := col.Close(); err != nil {
			slog.Warn("device collector close", slog.String("err", err.Error()))
		}
	})

	cleanup := func() {
		for i := len(cleanups) - 1; i >= 0; i-- {
			cleanups[i]()
		}
		// Unload the shared native handle once, after every raw and product
		// session has released its resources (idempotent if already unloaded).
		abi.Unload()
	}
	return server.NewRegistry(opts), cleanup, nil
}
