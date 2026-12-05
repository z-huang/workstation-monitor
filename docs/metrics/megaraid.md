# MegaRAID

Requires `storcli` (found as `storcli`, `storcli64` or
`/opt/MegaRAID/storcli/storcli64`). Hosts without it export nothing. The
collector runs storcli once a minute in the background and serves the last
result, so values may be up to a minute old.

Labels: `controller` is the controller number (`0` for `/c0`), `vd` the
virtual drive number, `drive` the disk's `<enclosure>:<slot>` as storcli
prints it (`252:0` is `/c0/e252/s0`).

| Metric | Type | Description |
| --- | --- | --- |
| `megaraid_controller_info{controller,model,serial,firmware}` | gauge | Controller identity; value is always 1. |
| `megaraid_virtual_drive_info{controller,vd,drive_group,raid_level,state,name}` | gauge | RAID array and its storcli state (`Optl`, `Dgrd`, `Pdgd`, `OfLn`, `Rec`, ...); value is always 1. |
| `megaraid_virtual_drive_optimal{controller,vd}` | gauge | 1 if the array's state is `Optl`, 0 otherwise (degraded, partially degraded, offline, ...). |
| `megaraid_virtual_drive_size_bytes{controller,vd}` | gauge | Usable size of the array in bytes. |
| `megaraid_physical_drive_info{controller,drive,drive_group,state,model,serial,media,interface}` | gauge | Disk and its storcli state (`Onln`, `Rbld`, `Offln`, `Failed`, `UGood`, `UBad`, `GHS`, `DHS`, `JBOD`, ...); `drive_group` is `-` when the disk is in no array. Value is always 1. |
| `megaraid_physical_drive_healthy{controller,drive}` | gauge | 1 if the disk's state is `Onln`, `GHS`, `DHS`, `UGood` or `JBOD`; 0 for anything else, including `Rbld`. |
| `megaraid_physical_drive_size_bytes{controller,drive}` | gauge | Size of the disk in bytes, as the controller uses it. |
| `megaraid_physical_drive_rebuild_progress_percent{controller,drive}` | gauge | Rebuild progress; exported only while the disk is rebuilding. |

The gauges below come from storcli's detailed drive information and are
exported only for disks that report them.

| Metric | Type | Description |
| --- | --- | --- |
| `megaraid_physical_drive_temperature_celsius{controller,drive}` | gauge | Disk temperature (°C). |
| `megaraid_physical_drive_media_errors{controller,drive}` | gauge | Media errors counted by the controller. |
| `megaraid_physical_drive_other_errors{controller,drive}` | gauge | Other errors counted by the controller, often link or cable problems. |
| `megaraid_physical_drive_predictive_failures{controller,drive}` | gauge | Predictive failure events counted by the controller. |
| `megaraid_physical_drive_smart_alert{controller,drive}` | gauge | 1 if the disk has flagged a S.M.A.R.T. alert, 0 otherwise. |

A disk that drops off the controller entirely disappears from the series;
its array then shows as degraded, so alert on
`megaraid_virtual_drive_optimal == 0` rather than on the disk count.

The same disks also appear in the [SMART](smart.md) metrics as type
`megaraid,N` when `smartctl` can reach them through the controller.
