# Contributing to device-exporter-for-sail

Thank you for your interest in contributing! This document explains how to set up a
development environment, the coding conventions we enforce, and how to submit changes.

By participating in this project you agree to abide by our
[Code of Conduct](CODE_OF_CONDUCT.md).

## Ways to contribute

- Report bugs and propose features via [GitHub issues](https://github.com/flytiger-eco/device-exporter-for-sail/issues).
- Improve documentation and examples.
- Submit code changes via pull requests.

For security issues, please follow [SECURITY.md](SECURITY.md) instead of opening a public issue.

## Development setup

Requirements:

- **Go 1.27+** (the module declares `go 1.27.0`).
- A C toolchain (`CGO_ENABLED=1` is required because the device-management bindings use cgo).
- `golangci-lint` v2 for linting.

The native SAIL libraries (`libhgml.so` / `libuki.so`) are loaded with `dlopen` at
**runtime**, so you do **not** need them — or SAIL hardware — to build, vet, or test:

```bash
CGO_ENABLED=1 go build ./...
CGO_ENABLED=1 go vet ./...
CGO_ENABLED=1 go test -race -count=1 ./...
```

Install and run the linter (it must be built with a Go toolchain at least as new as
`go.mod`; prebuilt releases can lag, so install from source):

```bash
go install github.com/golangci/golangci-lint/v2/cmd/golangci-lint@v2.15.0
golangci-lint run ./...
```

Dependencies are declared in `go.mod` and fetched at build time. The container image
materializes them with `go mod vendor` and builds with `-mod=vendor`; locally you can do
the same with `go mod vendor` after changing dependencies.

## Coding conventions

- **Language**: all comments, doc comments, log messages, and documentation are in English.
- **Doc comments**: every exported symbol has a doc comment beginning with its name; every
  package has a package comment.
- **Naming**: follow Go conventions — initialisms such as `ID`/`UUID` are capitalized
  consistently (`DeviceID`, `UUID`); use CamelCase, not `ALL_CAPS` or underscores.
- **Formatting**: `gofmt` and `goimports` must be clean.
- **Lint**: `golangci-lint run ./...` should report zero issues. The enabled linters and
  settings live in [.golangci.yml](.golangci.yml) (notably `gocyclo` min-complexity 30).
- **Errors**: wrap with `%w` where callers may need to inspect the cause; check returned
  errors (`errcheck` is enforced).
- **Metrics**: device telemetry uses the `sail_device_<name>_<unit>` naming scheme with
  Prometheus base units (bytes, watts, celsius, mhz; counters end in `_total`); allocation
  and pod-attribution metrics use the `sail_<name>` scheme. Utilization gauges are percentages
  in the range 0-100.
- **Tests**: add unit tests for new logic; run with `-race`. Hardware-dependent paths
  (real `dlopen`, device enumeration, kubelet sockets) must be isolated behind small,
  mockable interfaces so the whole suite passes without SAIL hardware.

## Submitting changes

1. Fork the repository and create a topic branch from the default branch.
2. Make your change with tests and documentation updates.
3. Ensure `go build`, `go vet`, `go test -race`, and `golangci-lint run` all pass locally.
4. Sign off your commits to certify the [Developer Certificate of Origin](https://developercertificate.org/)
   (`git commit -s`). We use the DCO instead of a CLA.
5. Open a pull request describing the motivation, the change, and how you verified it.
   Link any related issue.

CI runs `go vet`, `go test -race -count=1`, and `golangci-lint` on every push and pull
request; all three block merging.

## Reporting bugs

Open an issue with:

- What you expected vs. what happened.
- Steps to reproduce, including the exporter version/image tag and Kubernetes version.
- Relevant logs and node/SAIL details when relevant.

## License

This project is licensed under the [Apache License 2.0](LICENSE). By contributing, you agree
that your contributions are licensed under the same terms.
