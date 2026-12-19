# SMART

Disk health as the drives report it: overall pass or fail, temperature, wear,
and error counts. Use these to catch a failing disk before it fails. The data
comes from `smartctl` (`smartmontools`), which must be installed. Hosts
without it export nothing. The exporter must run as root to read the disks.

Every metric on this page has these labels:

| Label | Value |
| --- | --- |
| `device` | Device path from `smartctl --scan`, e.g. `/dev/sda` or `/dev/nvme0`. |
| `type` | Device type from `smartctl --scan`, e.g. `sat`, `scsi`, `nvme`, or `megaraid,N` for a disk behind a MegaRAID controller. |

`smart_device_info` also has `model` and `serial`. Use it to add the model to
other metrics, as in the last query below.

## Common queries

```promql
# Disks that failed their overall health check
smart_passed == 0

# SATA disks with sectors that are pending, unreadable or were remapped
smart_pending_sectors > 0 or smart_offline_uncorrectable_sectors > 0
  or smart_reallocated_sectors > 0

# Disks whose remapped sector count went up in the last day
delta(smart_reallocated_sectors[1d]) > 0

# Cable or backplane problems
delta(smart_udma_crc_errors[1d]) > 0

# NVMe drives with a critical warning
smart_critical_warning > 0

# SSDs that have used more than 80% of their rated write endurance
smart_endurance_used_percent > 80

# NVMe drives whose spare blocks are at or below the failure threshold
smart_spare_available_percent <= smart_spare_threshold_percent

# Bytes written per day to each NVMe drive
delta(smart_data_written_bytes[1d])

# Temperature, with the drive model as a label
smart_temperature_celsius * on (device, type) group_left (model) smart_device_info
```

## Caveats

- **Values can be up to 5 minutes old.** A background loop runs `smartctl` on
  every disk every 5 minutes, and scrapes serve the last result. Until the
  first pass after startup finishes, there are no SMART metrics.
- **A missing series means "not reported", not zero.** Each metric is
  exported only for drives that report it. Which ones a drive reports depends
  on its type, as noted under each metric below: ATA attributes for SATA
  disks, the health log for NVMe.
- **Disks `smartctl` can't read are skipped silently.** That includes
  permission errors and devices that time out after 10 s. If
  `smartctl --scan` itself fails, no SMART metrics are exported and
  `scrape_collector_success{collector="smart"}` is 0 (see
  [scrape.md](scrape.md)).
- **`device` doesn't match the `device` label in [disk.md](disk.md).** Here
  it is a path such as `/dev/sda`, and NVMe drives are named by controller
  (`/dev/nvme0`), not namespace (`nvme0n1`).
- **These are gauges even when they only go up.** Use `delta()` rather than
  `rate()` for changes over time.
- **Disks behind a MegaRAID controller** appear with `type="megaraid,N"` when
  `smartctl` can reach them through the controller. The controller's own view
  of the same disks is in [megaraid.md](megaraid.md).

## Metrics

### smart_device_info

Gauge. Always 1. Extra labels `model` and `serial`; each is `N/A` when the
drive doesn't report it.

### smart_passed

Gauge. Overall SMART health assessment: 1 = passed, 0 = failed. Missing if
the drive doesn't report one.

### smart_capacity_bytes

Gauge. User-addressable capacity in bytes.

### smart_temperature_celsius

Gauge. Current drive temperature in °C.

### smart_power_on_hours

Gauge. Total time the drive has been powered on, in hours.

### smart_power_cycle_count

Gauge. Number of times the drive has been powered on.

### smart_rotation_rate_rpm

Gauge. Spindle speed in RPM. 0 means a solid-state drive. NVMe drives always
report 0.

### smart_endurance_used_percent

Gauge. Share of the rated write endurance used, in percent. It can go above
100. SSDs only.

### smart_spare_available_percent

Gauge. Spare blocks left, in percent. SSDs only.

### smart_spare_threshold_percent

Gauge. Spare level, in percent, below which the drive reports itself as
failing. NVMe only.

### smart_reallocated_sectors

Gauge. Sectors remapped to the spare area (ATA attribute 5, raw value). ATA
only.

### smart_reported_uncorrectable_errors

Gauge. Errors that ECC could not correct (ATA attribute 187, raw value). ATA
only.

### smart_pending_sectors

Gauge. Unstable sectors waiting to be remapped (ATA attribute 197, raw
value). ATA only.

### smart_offline_uncorrectable_sectors

Gauge. Sectors that could not be read during offline scans (ATA attribute
198, raw value). ATA only.

### smart_udma_crc_errors

Gauge. Interface CRC errors (ATA attribute 199, raw value). These usually
point to a bad cable or backplane, not the disk. ATA only.

### smart_media_errors

Gauge. Unrecovered data integrity errors. NVMe only.

### smart_critical_warning

Gauge. NVMe critical warning bitmask. 0 means no warning; any other value
means the drive reports a problem. NVMe only.

### smart_unsafe_shutdowns

Gauge. Number of times the drive lost power without a clean shutdown. NVMe
only.

### smart_data_read_bytes

Gauge. Total bytes the host has read from the drive. The drive counts in
units of 512,000 bytes, so the value moves in steps of that size. NVMe only.

### smart_data_written_bytes

Gauge. Total bytes the host has written to the drive, in steps of 512,000
bytes. NVMe only.
