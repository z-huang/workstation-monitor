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

The gauges below are exported only for devices that report them, so a metric
missing for a disk means "not reported", not zero.

| Metric | Type | Reported by | Description |
| --- | --- | --- | --- |
| `smart_rotation_rate_rpm{device,type}` | gauge | all | Spindle speed in RPM; 0 means solid-state (always 0 for NVMe). |
| `smart_endurance_used_percent{device,type}` | gauge | SSD | Share of rated write endurance used (%); may exceed 100. |
| `smart_spare_available_percent{device,type}` | gauge | SSD | Remaining spare blocks (%). |
| `smart_spare_threshold_percent{device,type}` | gauge | NVMe | Spare level below which the device reports a failure (%). |
| `smart_reallocated_sectors{device,type}` | gauge | ATA | Attribute 5 raw value: sectors remapped to spare area. |
| `smart_reported_uncorrectable_errors{device,type}` | gauge | ATA | Attribute 187 raw value: errors ECC could not correct. |
| `smart_pending_sectors{device,type}` | gauge | ATA | Attribute 197 raw value: unstable sectors waiting to be remapped. |
| `smart_offline_uncorrectable_sectors{device,type}` | gauge | ATA | Attribute 198 raw value: sectors unreadable in offline scans. |
| `smart_udma_crc_errors{device,type}` | gauge | ATA | Attribute 199 raw value: interface CRC errors (cable/backplane). |
| `smart_media_errors{device,type}` | gauge | NVMe | Unrecovered data integrity errors. |
| `smart_critical_warning{device,type}` | gauge | NVMe | Critical warning bitmask; 0 = no warning. |
| `smart_unsafe_shutdowns{device,type}` | gauge | NVMe | Number of unsafe shutdowns. |
| `smart_data_read_bytes{device,type}` | gauge | NVMe | Total bytes read by the host. |
| `smart_data_written_bytes{device,type}` | gauge | NVMe | Total bytes written by the host. |
