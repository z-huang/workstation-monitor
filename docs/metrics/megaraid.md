# MegaRAID

State of Broadcom/LSI MegaRAID controllers, their RAID arrays (virtual
drives) and the disks attached to them. Use these to see whether an array is
degraded, which disk failed, and how far a rebuild has got. The data comes
from `storcli`, found as `storcli`, `storcli64` or
`/opt/MegaRAID/storcli/storcli64`. Hosts without it export nothing.

Labels shared by the metrics on this page:

| Label | Value |
| --- | --- |
| `controller` | Controller number: `0` for `/c0`. |
| `vd` | Virtual drive (array) number, on array metrics. |
| `drive` | Disk position as `<enclosure>:<slot>`, as storcli prints it, on disk metrics. `252:0` is `/c0/e252/s0`. |

The `_info` metrics carry the descriptive labels (model, state, RAID level,
and so on) and always have the value 1.

## Common queries

```promql
# Arrays that are not optimal (degraded, rebuilding, offline, ...)
megaraid_virtual_drive_optimal == 0

# The same, with the state storcli reports
megaraid_virtual_drive_info{state!="Optl"}

# Disks that need attention, with their state
megaraid_physical_drive_info{state!~"Onln|GHS|DHS|UGood|JBOD"}

# Rebuilds in progress, in percent
megaraid_physical_drive_rebuild_progress_percent

# Disks whose error counts went up in the last day
delta(megaraid_physical_drive_media_errors[1d]) > 0
delta(megaraid_physical_drive_other_errors[1d]) > 0

# Disks that predict their own failure
megaraid_physical_drive_smart_alert == 1 or megaraid_physical_drive_predictive_failures > 0
```

## Caveats

- **Values can be up to a minute old.** A background loop runs storcli once a
  minute, and scrapes serve the last result. Until the first pass after
  startup finishes, there are no MegaRAID metrics.
- **A disk that drops off the controller disappears.** Its series are simply
  gone, not set to 0. The array it belonged to shows as degraded, so alert on
  `megaraid_virtual_drive_optimal == 0` rather than on the number of disks.
- **A rebuilding disk counts as unhealthy.** `megaraid_physical_drive_healthy`
  is 0 while its state is `Rbld`, and returns to 1 once the rebuild finishes.
- **If any storcli call fails, the whole page is empty for that pass.** Each
  pass runs three storcli commands with a 30 s timeout each.
  `scrape_collector_success{collector="megaraid"}` is then 0 (see
  [scrape.md](scrape.md)).
- **Sizes are approximate.** storcli prints sizes with binary units and three
  decimals (a 6 TB disk shows as `5.457 TB`), and the exporter converts that
  text to bytes.
- **The same disks may also appear in [smart.md](smart.md)** with
  `type="megaraid,N"`, when `smartctl` can reach them through the controller.

## Metrics

### megaraid_controller_info

Gauge. Always 1. Extra labels `model`, `serial` and `firmware` (the firmware
package build). Each is `N/A` when storcli doesn't report it.

### megaraid_virtual_drive_info

Gauge. Always 1. One series per array, with extra labels `drive_group`,
`raid_level` (e.g. `RAID5`), `name`, and `state`. `state` is storcli's short
form: `Optl` (optimal), `Dgrd` (degraded), `Pdgd` (partially degraded),
`OfLn` (offline), `Rec` (recovering), and others.

### megaraid_virtual_drive_optimal

Gauge. 1 if the array's state is `Optl`, 0 for any other state.

### megaraid_virtual_drive_size_bytes

Gauge. Usable size of the array in bytes.

### megaraid_physical_drive_info

Gauge. Always 1. One series per disk, with extra labels:

- `state`: storcli's short form, such as `Onln` (online, in an array),
  `Rbld` (rebuilding), `Offln` (offline), `Failed`, `UGood` (unconfigured
  good), `UBad` (unconfigured bad), `GHS` (global hot spare), `DHS`
  (dedicated hot spare) or `JBOD`.
- `drive_group`: the drive group (array) the disk is in, or `-` if none.
- `model`, `serial`: `N/A` when not reported.
- `media`: e.g. `HDD` or `SSD`.
- `interface`: e.g. `SATA` or `SAS`.

### megaraid_physical_drive_healthy

Gauge. 1 if the disk's state is `Onln`, `GHS`, `DHS`, `UGood` or `JBOD`. 0 for
any other state, including `Rbld`.

### megaraid_physical_drive_size_bytes

Gauge. Size of the disk in bytes, as the controller uses it.

### megaraid_physical_drive_rebuild_progress_percent

Gauge. Rebuild progress in percent. Exported only while the disk is
rebuilding.

### megaraid_physical_drive_temperature_celsius

Gauge. Disk temperature in °C, as reported to the controller. Missing if the
disk doesn't report it.

### megaraid_physical_drive_media_errors

Gauge. Media errors the controller has counted on the disk. Missing if not
reported.

### megaraid_physical_drive_other_errors

Gauge. Other (non-media) errors the controller has counted on the disk. These
are often link or cable problems. Missing if not reported.

### megaraid_physical_drive_predictive_failures

Gauge. Predictive failure events the controller has counted on the disk.
Missing if not reported.

### megaraid_physical_drive_smart_alert

Gauge. 1 if the disk has flagged a S.M.A.R.T. alert, 0 if not. Missing if not
reported.
