# SMART

Requires `smartctl` (`smartmontools`). The collector runs as root and caches
results for 5 minutes because SMART queries are relatively slow.

| Metric | Type | Description |
| --- | --- | --- |
| `smart_device_info{device,type,model,serial}` | gauge | Device identity; value is always 1. |
| `smart_passed{device,type}` | gauge | Overall SMART health (1 = passed, 0 = failed). |
| `smart_capacity_bytes{device,type}` | gauge | User-addressable capacity in bytes. |
| `smart_temperature_celsius{device,type}` | gauge | Device temperature (°C). |
| `smart_power_on_hours{device,type}` | gauge | Cumulative power-on time in hours. |
| `smart_power_cycle_count{device,type}` | gauge | Number of power cycles. |
