# device-exporter-for-sail

A Prometheus exporter for SAIL accelerators. It runs as a DaemonSet on
SAIL nodes, collects device telemetry, identity and topology through the SAIL
management library `libhgml`
([go-hgml](https://github.com/flytiger-eco/go-hgml)), and attributes devices to the
pods that hold them via the kubelet pod-resources API.

It is the monitoring companion of
[device-plugin-for-sail](https://github.com/flytiger-eco/device-plugin-for-sail)
and follows the same open-source conventions.

## Features

- **Device telemetry** (`sail_device_*`) — clocks, temperature, power, energy,
  framebuffer memory, utilization, ECC counters, retired/remapped rows, PCIe state,
  profiling activity (SM/tensor/DRAM/integer), SAIL cache hit rates and per-link ICN
  throughput, with units encoded in the metric names.
- **Device identity and topology** — UUID, minor number, model name, PCI bus ID and
  NUMA affinity as metric labels, sourced from the SAIL management library.
- **Pod attribution** — metrics for devices held by workloads are stamped with
  the holder's `namespace`/`pod`/`container` from the kubelet pod-resources API,
  with `uid` resolved via a Kubernetes API pod GET (whole devices and MIG instances). A device held by several
  pods is fanned out into one series per pod/container; devices with no mapped
  holder — and all devices when pod mapping is disabled or the pod-resources
  lookup fails — keep only the device labels.
- **MIG instance metrics** — per-MIG-instance telemetry with `mig_uuid` /
  `mig_profile` / `gpu_instance_id` labels.
- **Allocation confirmation** (`sail_*`) — node-level validity gauge plus per-device
  allocation state, so downstream automation can distinguish "idle" from "unknown".

## How it works

The exporter runs as a DaemonSet on SAIL nodes:

1. **Telemetry** — `pkg/collector` loads `libhgml.so` via
   [go-hgml](https://github.com/flytiger-eco/go-hgml) and samples each device through
   typed accessors, bulk field values and GPM profiling, converting them into
   `sail_device_*` metrics on every scrape.
2. **Identity/topology** — `pkg/hgmlinfo` supplements each device with its minor
   number, NUMA node and ICN link state.
3. **Pod attribution** — `pkg/podmapper` lists the kubelet pod-resources API and maps
   device IDs (UUID or numeric index) to the pods/containers holding them;
   `pkg/mig` does the same for MIG instances.
4. **Allocation** — `pkg/alloc` derives `sail_*` allocation metrics from the confirmed
   mapping; when the mapping cannot be confirmed the validity gauge is 0 and
   allocation quantities are suppressed (fail closed — "unknown" is never "idle").
5. **Serving** — `pkg/server` renders the Prometheus text exposition on `/metrics`
   and exposes `/healthz` / `/readyz` probes.

## Requirements

- Kubernetes >= 1.22 (kubelet pod-resources API `v1`).
- SAIL nodes with the SAIL driver and SDK installed.
- The runtime libraries `libhgml.so` / `libuki.so` (x86-64;
  **not bundled** in this repository or its container image — see
  [Runtime libraries](#runtime-libraries)).

## Runtime libraries

The exporter `dlopen`s native management libraries at runtime; none of them are
bundled in this repository or its container image:

| Library | Provided by | Role |
|---|---|---|
| `libhgml.so` | SAIL SDK/driver | Device telemetry, identity, topology, MIG |
| `libuki.so` | SAIL SDK/driver | Dependency of `libhgml.so` |

The container must be able to load them at runtime. Two options:

1. **Host mounts** — mount the node's library directories into the container and
   point `LD_LIBRARY_PATH` at the mounts (the Helm chart supports this via
   `runtimeLibraries.*`):

   ```yaml
   env:
     - name: LD_LIBRARY_PATH
       value: /opt/ppu-sdk/lib
   volumeMounts:
     - name: ppu-sdk-lib
       mountPath: /opt/ppu-sdk/lib
       readOnly: true
   volumes:
     - name: ppu-sdk-lib
       hostPath:
         path: /usr/local/SAIL_SDK/targets/x86_64-linux/lib
         type: Directory
   ```

2. **Authorized base image** — build the exporter image from a base image that
   already contains the libraries under a license that permits your distribution.

Building and testing the exporter requires neither these libraries nor SAIL
hardware; they are only needed when the binary runs on a node.

## Container image

Release images are built and published to
`ghcr.io/flytiger-eco/device-exporter-for-sail` by the release Docker workflow
(version tags `vX.Y.Z`; `edge-<commit>` for branch dispatches). The shipped Helm chart and
standalone manifests pull **without registry credentials**, so the package must
be publicly pullable.

A newly created GHCR package can default to private. On the **first release**,
make the package public (Package settings -> Change package visibility) and
confirm an unauthenticated pull:

```sh
docker pull ghcr.io/flytiger-eco/device-exporter-for-sail:v0.1.0
```

The release workflow enforces this automatically: after pushing it fetches the
manifest with an anonymous token and fails the run if the tag is not publicly
pullable, so a release can never succeed while remaining undeployable.

Published tags are **immutable**. Before pushing, the workflow inspects the
destination tag (authenticated read, private packages included) and verifies a
`linux/amd64` image whose `org.opencontainers.image.revision` label matches the
checked-out commit:

- tag absent -> build `linux/amd64` and publish;
- tag present with the same revision -> **reuse it as-is** (no rebuild, no digest
  change), which makes the first-release visibility retry safe: re-run the same
  commit after making the package public;
- tag present with a different revision, or no `linux/amd64` image -> rejected,
  unless the dispatch input `overwrite=true` is set explicitly (then rebuild and
  replace). This keeps deployments pinned to a version (with
  `imagePullPolicy: IfNotPresent`) from silently receiving different code under
  the same tag.

Traceability is carried by the `org.opencontainers.image.revision` label. A
`sha-<commit>` (or `edge-<commit>`) input tag must match the checked-out commit;
dispatching on a branch with an empty `tag` publishes `edge-<commit>`. Each
destination tag has its own concurrency lock, so distinct requested tags never
displace one another and same-tag publishes serialize; build-only dry runs are
isolated from publishes. `overwrite` applies to manual dispatches only; a tag
push can never re-tag an existing version from a different commit (the org tag
ruleset forbids tag updates). Concurrent dispatches of the same tag from
different commits: the first successful publish wins; later same-tag runs from
other commits are rejected unless `overwrite=true`. Do not run them in parallel.

## Quick start

Install via Helm (creates the RBAC and the DaemonSet):

```sh
helm install device-exporter-for-sail install/device-exporter-for-sail -n kube-system \
  --set runtimeLibraries.sdkHostPath=/usr/local/SAIL_SDK/targets/x86_64-linux/lib
```

**Stack-level placement**: the chart defaults to the required SAIL node affinity
(the exporter exits on nodes without SAIL devices). An umbrella chart (e.g.
sail-infra-stack) can add `global.nodeSelector` / `global.nodeAffinity.matchExpressions`,
merged (AND-ed into every affinity term) with local values winning;
`ignoreGlobalNodePlacement=true` opts the component out of the globals.

Then scrape the pods on port 9400, or port-forward one pod:

```sh
kubectl -n kube-system port-forward ds/device-exporter-for-sail 9400:9400
curl -s localhost:9400/metrics | grep sail_device_
```

See [docs/](docs/) for the Grafana dashboard and deployment notes.

## Configuration

Every flag has an environment-variable counterpart (env wins over the flag default;
an explicit flag wins over the env).

| Env var | Flag | Default | Purpose |
|---|---|---|---|
| `EXPORTER_ADDRESS` | `--address` | `:9400` | Listen address for the HTTP server |
| `EXPORTER_TELEMETRY_PATH` | `--telemetry-path` | `/metrics` | Metrics exposition path |
| `EXPORTER_POD_RESOURCES_SOCKET` | `--pod-resources-socket` | `/var/lib/kubelet/pod-resources/kubelet.sock` | Kubelet pod-resources socket |
| `EXPORTER_RESOURCE_NAME` | `--resource-name` | `t-head.cn/ppu` | Device-plugin resource name to match in pod-resources |
| `EXPORTER_ENABLE_POD_MAPPING` | `--enable-pod-mapping` | `true` | Stamp pod/namespace/container/uid labels |
| `EXPORTER_ENABLE_MIG` | `--enable-mig` | `true` | Collect MIG instance metrics |
| `EXPORTER_HOSTNAME` | `--hostname` | node hostname | Value of the `hostname` label |
| `EXPORTER_LOG_LEVEL` | `--log-level` | `info` | Log level (debug/info/warn/error) |
| `EXPORTER_DEMO` | `--demo` | `false` | Run with synthetic data (no hardware required); values are illustrative, not measurements |

`--resource-name` must match the extended resource advertised by the device plugin
on the node (the open-source device-plugin-for-sail uses `t-head.cn/ppu`).

## Metric naming and label contracts

Device telemetry uses `sail_device_<name>_<unit>` with the unit encoded in the
metric name (`bytes`, `watts`, `celsius`, `mhz`, `millijoules`, `percent`,
`bytes_per_second`; counters end in `_total`). Note the deliberate exceptions to
strict Prometheus base units: clocks are reported in MHz (not Hz), energy in
millijoules (not joules), and utilization, cache-hit-rate and fan gauges are
percentages in the range 0-100 (not 0-1 ratios). Allocation and attribution
metrics use `sail_<name>`.

The complete metric catalogue is in [docs/metrics.md](docs/metrics.md); the live
set is always `curl -s localhost:9400/metrics`.

Examples:

| Metric | Type | Meaning |
|---|---|---|
| `sail_device_sm_clock_mhz` | gauge | SM clock frequency |
| `sail_device_temperature_celsius` | gauge | Device temperature |
| `sail_device_power_usage_watts` | gauge | Power draw |
| `sail_device_memory_used_bytes` | gauge | Framebuffer memory used |
| `sail_device_memory_total_bytes` | gauge | Framebuffer memory total |
| `sail_device_utilization_percent` | gauge | Compute utilization (0-100) |
| `sail_device_energy_consumption_millijoules_total` | counter | Total energy consumption |
| `sail_allocation_valid` | gauge | Allocation data confirmed this scrape (1) or unknown (0) |
| `sail_device_allocated` | gauge | Device held by at least one pod (1) or not (0) |
| `sail_allocated_devices` | gauge | Number of devices with confirmed allocation |

Device metrics carry the labels `device` (UUID), `minor`, `modelName`, `hostname`
(plus `pci_bus_id` and `numa_node` when available). Pod attribution adds
`namespace`, `pod`, `container` and `uid` (when known) to attributed devices only,
one series per holding pod/container. MIG instance metrics add `mig_uuid`,
`mig_profile`, `gpu_instance_id`.

### Profiling (GPM) metrics

The profiling activity ratios (`sail_device_sm_utilization_percent`,
`sail_device_tensor_pipe_utilization_percent`, …), SAIL cache hit rates
(`sail_device_ksd_cache_hit_rate_percent`, `sail_device_kvd_cache_hit_rate_percent`,
`sail_device_l2_cache_hit_rate_percent`) and the GPM throughput gauges
(`sail_device_pcie_transmit_bytes_per_second`,
`sail_device_pcie_receive_bytes_per_second` and `sail_device_icn_*_bytes_per_second`,
including per-link ICN) are computed from GPM samples. The similarly named
`sail_device_pcie_transmit_throughput_bytes_per_second` /
`sail_device_pcie_receive_throughput_bytes_per_second` gauges come from the typed
PCIe throughput accessor instead and are exported even when GPM capture is
unavailable. The GPM throughput gauges assume the library reports MiB/s and
convert to bytes/s; that firmware unit assumption is pending verification
against known traffic.

GPM sample capture is **exclusive per device**: when another consumer
(for example a production monitoring exporter) already holds the device's GPM
stream, capture reports "in use" and the GPM-derived metrics are skipped for
that scrape while all other telemetry continues to be exported. GPM metrics
appear only from the second scrape onward: the first scrape records the baseline
sample that rates are computed against.

**Side effect:** sample capture requires GPM streaming on the device. The
exporter enables streaming when it is not already on — a per-device setting
change visible to other consumers while it runs. On clean shutdown it disables
streaming again only on the devices it enabled itself; streams that were already
on are left untouched (a crash or SIGKILL skips this restore). Run this exporter
as the sole GPM consumer on a node to collect the profiling metrics.

## Development

See [CONTRIBUTING.md](CONTRIBUTING.md) for the development setup, coding conventions,
and pull-request process. In short:

```bash
go mod download
CGO_ENABLED=1 go build ./...
CGO_ENABLED=1 go vet ./...
CGO_ENABLED=1 go test -race -count=1 ./...
golangci-lint run ./...
```

No SAIL hardware or native libraries are needed to build and test — the management
libraries are loaded with `dlopen` at runtime only.

## Community

- [Contributing](CONTRIBUTING.md)
- [Code of Conduct](CODE_OF_CONDUCT.md)
- [Security policy](SECURITY.md)

## License

Apache License 2.0 — see [LICENSE](LICENSE).

## Chart image pinning

Released charts set `image.digest` to the exact published image digest; a
nonempty `image.digest` overrides `image.tag`. To deploy a different image, clear
`image.digest` (set `""`) and set `image.repository`/`image.tag`, or set
`image.repository` and `image.digest` together.
