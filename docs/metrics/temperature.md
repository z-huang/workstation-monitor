# Temperature

Hardware sensor temperatures: CPU packages and cores, NVMe drives, network
cards, the motherboard, and anything else with a kernel sensor driver. The
data comes from hwmon in sysfs (`/sys/class/hwmon`). Machines without
hwmon, such as some Raspberry Pi images, fall back to
`/sys/class/thermal`. GPU and disk temperatures are also reported on
[gpu.md](gpu.md) and [smart.md](smart.md).

Every metric on this page has these labels:

| Label | Value |
| --- | --- |
| `chip` | Sensor chip name from hwmon, e.g. `coretemp`, `k10temp` or `nvme`. When several chips share a name, as on dual-socket machines or with several NVMe drives, they get a suffix: `coretemp.0`, `coretemp.1`. |
| `sensor` | The sensor's label, lowercased with spaces replaced by `_`, e.g. `package_id_0` or `composite`. Sensors without a label use the sysfs name, e.g. `temp1`. |

## Common queries

```promql
# Hottest sensor on each host
max by (instance) (temperature_celsius)

# Sensors within 5 °C of their critical threshold
temperature_celsius > (temperature_critical_celsius > 0) - 5

# Sensors above their high threshold
temperature_celsius > (temperature_high_celsius > 0)
```

## Caveats

- **A threshold of 0 means unknown.** Many sensors don't report a high or
  critical threshold, and the `/sys/class/thermal` fallback never does.
  Filter with `> 0` before comparing, as in the queries above.
- **`.N` suffixes follow hwmon order, which can change.** The suffix is
  assigned in the order the chips appear under `/sys/class/hwmon`, and
  the kernel can number them differently after a reboot or when a device
  is added. Don't rely on `nvme.1` always being the same drive.
- **The fallback uses different labels.** With `/sys/class/thermal`,
  `chip` is the zone's type (e.g. `cpu-thermal`) and `sensor` is always
  `temp`.

## Metrics

### temperature_celsius

Gauge. Current temperature in degrees Celsius.

### temperature_high_celsius

Gauge. The sensor's high threshold (`tempN_max`) in degrees Celsius, or 0 if
unknown.

### temperature_critical_celsius

Gauge. The sensor's critical threshold (`tempN_crit`) in degrees Celsius, or
0 if unknown.
