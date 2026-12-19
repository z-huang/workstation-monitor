# Metrics

workstation-monitor exposes everything at `/metrics` (configurable with
`--web.telemetry-path`). Each page below covers one area: what it is for,
where the data comes from, useful queries, caveats, and every metric.

## Where to look

| Question | Page |
| --- | --- |
| Is the machine busy, and with what? | [cpu.md](cpu.md), [load.md](load.md), [memory.md](memory.md) |
| Which user or process is using the CPU, memory or GPU? | [user.md](user.md), [process.md](process.md), [gpu.md](gpu.md) |
| Who is loading the NAS? | [nfs.md](nfs.md#per-process-nfs-ebpf) |
| Is a disk filling up or failing? | [disk.md](disk.md), [smart.md](smart.md), [megaraid.md](megaraid.md) |
| Is a user over their disk quota? | [quota.md](quota.md) |
| Does the host need updates or a reboot? | [apt.md](apt.md), [host.md](host.md) |
| Is it running hot? | [temperature.md](temperature.md) |
| Is the exporter itself working? | [scrape.md](scrape.md) |

## All pages

| Page | Metric prefix |
| --- | --- |
| [CPU](cpu.md) | `cpu_` |
| [Memory & swap](memory.md) | `memory_`, `swap_` |
| [Load](load.md) | `load_` |
| [Host](host.md) | `host_` |
| [Temperature](temperature.md) | `temperature_` |
| [Disk](disk.md) | `disk_` |
| [SMART](smart.md) | `smart_` |
| [MegaRAID](megaraid.md) | `megaraid_` |
| [Quota (ext4, XFS)](quota.md) | `quota_` |
| [Network](network.md) | `network_` |
| [NFS](nfs.md) | `nfs_`, `mountstats_nfs_`, `process_nfs_`, `user_nfs_` |
| [GPU](gpu.md) | `gpu_` |
| [User](user.md) | `user_` |
| [Process](process.md) | `process_` (with a `pid` label) |
| [APT updates](apt.md) | `apt_` |
| [Scrape](scrape.md) | `scrape_` |

The standard Go client metrics are also exposed: `go_*` for the Go runtime,
and `process_*` without a `pid` label for the exporter's own process. Don't
confuse the latter with the per-process metrics in [process.md](process.md),
which always have a `pid` label.
