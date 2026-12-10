# Reproducibility scope: the Go binary is reproducible given the pinned
# toolchain image digest, the committed go.mod / go.sum (no `go mod tidy`,
# which would rewrite them) and -mod=vendor + -trimpath, so the compiler never
# reaches the network. When a vendor/ tree is present in the build context it
# is used as-is; otherwise it is materialized with `go mod vendor`. The runtime
# layer is NOT bit-for-bit reproducible: apt package versions are not pinned.
# Base images are pinned by digest; refresh the digests deliberately when
# bumping versions. Works with both the BuildKit and the legacy builder.
FROM golang:1.27.0@sha256:4013ae0f9e7994f8535c58c811f8f863fbed38b72e0d51e6592156f758d66146 AS builder
WORKDIR /go/src/github.com/flytiger-eco/device-exporter-for-sail
COPY . .

# Neutral module-proxy default; override for restricted networks with
# `docker build --build-arg GOPROXY=<your-proxy>`.
ARG GOPROXY=https://proxy.golang.org,direct
ENV GOPROXY=${GOPROXY} \
    CGO_ENABLED=1
RUN if [ ! -d vendor ]; then go mod vendor; fi && \
    go build -mod=vendor -ldflags "-s -w" -trimpath -o /usr/bin/device-exporter-for-sail ./cmd

FROM ubuntu:24.04@sha256:168a88cc61bdd95c8f871e3903d4e0a525e340c2b28a70dadd6d1503ecc7c391
COPY --from=builder /usr/bin/device-exporter-for-sail /usr/bin/device-exporter-for-sail
COPY run.sh /opt/run.sh

# ca-certificates only: liveness/readiness probes are kubelet HTTP GETs, so no
# curl is needed in the image. No `apt-get upgrade` (it would make the layer
# depend on the build date); clean the apt lists to keep the layer small.
RUN apt-get update && \
    apt-get install -y --no-install-recommends ca-certificates && \
    rm -rf /var/lib/apt/lists/*

# Runtime libraries: libhgml.so / libuki.so (SAIL SDK/driver) are
# proprietary components and are NOT bundled in this image. Provide them at
# runtime via host mounts from the node's SDK installation (with
# LD_LIBRARY_PATH pointing at the mount) or an authorized base image. See the
# "Runtime libraries" section of README.md.

# The exporter runs as root: HGML opens the root-owned SAIL device nodes
# (/dev/alixpu*) and the DaemonSet is privileged for device-cgroup access.
# Adopting a non-root USER needs hardware confirmation of the device-node
# ownership/permissions first.
RUN chmod +x /usr/bin/device-exporter-for-sail && \
    chmod +x /opt/run.sh
CMD ["/opt/run.sh"]
