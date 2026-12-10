# Deployment and dashboards

## Deploy

### Helm (recommended)

```sh
helm install device-exporter-for-sail install/device-exporter-for-sail -n kube-system \
  --set runtimeLibraries.sdkHostPath=/usr/local/SAIL_SDK/targets/x86_64-linux/lib
```

`runtimeLibraries.sdkHostPath` mounts the node's SAIL SDK library directory
(`libhgml.so` / `libuki.so`) read-only and sets `LD_LIBRARY_PATH`. When using an
image that already contains the libraries, set `runtimeLibraries.bundledInImage=true`
(the host mount and `LD_LIBRARY_PATH` are then skipped); leaving `sdkHostPath` empty
without `bundledInImage=true` fails the render.

Useful values:

- `exporter.resourceName` — the device-plugin extended resource to match in
  pod-resources (default `t-head.cn/ppu`). Set it to the resource advertised by
  the device plugin on your nodes.
- `exporter.enablePodMapping` / `exporter.enableMIG` — toggle pod attribution and
  MIG instance metrics.
- `runtimeLibraries.ldLibraryPath` — explicit `LD_LIBRARY_PATH` override when the
  libraries live in nested subdirectories of the mounts.
- `nodeSelector` / `tolerations` — schedule onto SAIL nodes.

### Standalone manifests

```sh
kubectl apply -f install/rbac.yaml
kubectl apply -f install/device-exporter-for-sail-ds.yaml
```

The standalone DaemonSet mounts the node SDK libraries and sets `LD_LIBRARY_PATH`
by default; adjust the host path for your layout (or use an image that bundles the
libraries), and set `EXPORTER_RESOURCE_NAME` to match your device plugin.

## Verify

```sh
kubectl -n kube-system port-forward ds/device-exporter-for-sail 9400:9400
curl -s localhost:9400/metrics | grep sail_device_
curl -s localhost:9400/metrics | grep sail_
```

Device metrics carry `device`/`minor`/`modelName`/`hostname` (plus `pci_bus_id`
and `numa_node`); allocated devices also carry `namespace`/`pod`/`container`/`uid`.

## Grafana dashboard

Import [grafana-dashboard.json](grafana-dashboard.json) into Grafana (Dashboards →
Import). It provides temperature, power, utilization, framebuffer memory, SM
clock, ECC error rates, cache hit rates, ICN throughput and allocation panels,
with `hostname`/`device` template variables. Device panels aggregate with
`max by (hostname, device)` so a device shared by several pods is shown once.
Select your Prometheus datasource when importing.

## Metric catalogue

Device telemetry (`sail_device_*`) covers clocks, temperature, power/energy,
utilization, framebuffer memory, PCIe link state, ECC mode/counters, retired and
remapped rows, profiling activity ratios, SAIL cache hit rates, PCIe/ICN
throughput (aggregate and per-link) and ICN counters. Allocation metrics
(`sail_*`) report attribution validity and per-device allocation state.

The complete per-metric reference is [metrics.md](metrics.md). See the README
"Metric naming and label contracts" section for the naming scheme and the GPM
exclusivity note for profiling metrics.
