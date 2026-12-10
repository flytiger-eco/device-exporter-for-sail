# Changelog

All notable changes to this project are documented in this file.

The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.1.0/),
and this project adheres to [Semantic Versioning](https://semver.org/spec/v2.0.0.html).

## [Unreleased]

Initial open-source release of the SAIL Prometheus exporter, aligned with the
device-plugin-for-sail open-source standard.

### Added

- Project scaffolding and open-source standard files (LICENSE, NOTICE, README,
  CONTRIBUTING, CODE_OF_CONDUCT, SECURITY, CHANGELOG, CI, lint config, Makefile,
  multi-stage Dockerfile).
- Device telemetry collector (`sail_device_*`) built on the SAIL
  management library (libhgml.so) via go-hgml: typed accessors, bulk field
  values and GPM profiling (activity ratios, cache hit rates, PCIe/ICN
  throughput). Scrapes are serialized; throughput is normalized to bytes/s.
  Aggregate ICN packet/byte/error counters are computed by summing per-link
  (scoped) field values; packet rates, overall health and XID errors are
  derived in the exporter.
- Device identity/topology supplement (`pkg/hgmlinfo`).
- Pod attribution via the kubelet pod-resources API (`pkg/podmapper`).
- MIG instance metrics and attribution (`pkg/mig`).
- Allocation confirmation metrics (`sail_*`, `pkg/alloc`), fail-closed when
  device identity or the pod mapping cannot be confirmed.
- Prometheus HTTP server with `/metrics` and health probes (`pkg/server`).
- Helm chart and example Grafana dashboard.

### Known limitations

- GPM profiling sample capture is exclusive per device; when another consumer
  holds the device's GPM stream the profiling metrics are skipped (other
  telemetry continues). The exporter enables GPM streaming on devices where it
  is off and restores the prior state on clean shutdown; GPM metrics appear from
  the second scrape on.
