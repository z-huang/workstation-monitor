# Network

Traffic, errors and drops per network interface. Use these to see how much a
host sends and receives, and whether a link is dropping or corrupting
packets. The data comes from `/proc/net/dev`.

Every metric on this page has one label, `interface`, the interface name as
the kernel shows it (for example `eno1`, `docker0`, `veth1a2b3c4`).

## Common queries

```promql
# Receive and transmit rate per interface, in bits/s
rate(network_receive_bytes_total[5m]) * 8
rate(network_transmit_bytes_total[5m]) * 8

# Top 10 hosts by inbound traffic, ignoring container and bridge interfaces
topk(10, sum by (instance) (
  rate(network_receive_bytes_total{interface!~"veth.*|docker.*|br-.*"}[5m])
))

# Interfaces with receive or transmit errors in the last hour
increase(network_receive_errors_total[1h]) > 0
increase(network_transmit_errors_total[1h]) > 0

# Interfaces dropping packets, in packets/s
rate(network_receive_drop_total[5m]) > 0
rate(network_transmit_drop_total[5m]) > 0
```

## Caveats

- **Only `lo` is skipped.** Virtual interfaces such as `docker0`, `veth*`,
  bridges and VPN tunnels are all reported. Traffic that passes through a
  bridge is counted on each interface it crosses, so summing over all
  interfaces overstates what goes over the wire. Filter by `interface` before
  you sum.
- **In a container, use the host's network namespace.** `/proc/net/dev`
  shows the interfaces of the namespace the exporter runs in. Without
  `--network=host`, a containerized exporter reports the container's own
  interfaces, not the host's.

## Metrics

### network_receive_bytes_total

Counter. Bytes received on the interface. Multiply `rate()` by 8 for bits/s.

### network_transmit_bytes_total

Counter. Bytes transmitted on the interface. Multiply `rate()` by 8 for
bits/s.

### network_receive_packets_total

Counter. Packets received on the interface.

### network_transmit_packets_total

Counter. Packets transmitted on the interface.

### network_receive_errors_total

Counter. Receive errors the driver reported on the interface.

### network_transmit_errors_total

Counter. Transmit errors the driver reported on the interface.

### network_receive_drop_total

Counter. Inbound packets dropped on the interface.

### network_transmit_drop_total

Counter. Outbound packets dropped on the interface.
