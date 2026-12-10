#!/bin/bash
# exec so the exporter becomes PID 1 and receives kubelet's SIGTERM directly,
# enabling graceful shutdown (otherwise bash ignores SIGTERM forwarding).
# Forward the container args/flags ("$@") to the exporter.
exec /usr/bin/device-exporter-for-sail "$@"
