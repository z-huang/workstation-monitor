# Disk

Filesystem space per mount point, and I/O counters per block device. Use
these to see whether a filesystem is filling up and how busy each disk is.
Space comes from `statfs()` on each mount; I/O comes from `/proc/diskstats`.
For disk health, see [smart.md](smart.md) and [megaraid.md](megaraid.md).

The metrics come in two groups with different labels:

| Label | Used by | Value |
| --- | --- | --- |
| `mountpoint` | space metrics | Where the filesystem is mounted, e.g. `/data`. |
| `fstype` | space metrics | Filesystem type, e.g. `ext4`, `xfs`. |
| `device` | I/O metrics | Kernel device name, e.g. `sda`, `sda1`, `nvme0n1`, `dm-0`. |

The two groups share no label, so a mount point can't be joined to its device
directly.

## Common queries

```promql
# Filesystems more than 90% full
disk_used_percent > 90

# Filesystems that will be full within a day at the current rate
predict_linear(disk_used_percent[6h], 86400) > 100

# Read and write bytes/s per disk (iostat rkB/s and wkB/s, times 1024)
rate(disk_read_bytes_total[5m])
rate(disk_written_bytes_total[5m])

# Read and write IOPS (iostat r/s and w/s)
rate(disk_reads_completed_total[5m])
rate(disk_writes_completed_total[5m])

# Utilization in percent (iostat %util)
rate(disk_io_time_seconds_total[5m]) * 100

# Average read and write latency in ms (iostat r_await and w_await)
rate(disk_read_time_seconds_total[5m]) / rate(disk_reads_completed_total[5m]) * 1000
rate(disk_write_time_seconds_total[5m]) / rate(disk_writes_completed_total[5m]) * 1000

# Average queue length (iostat aqu-sz)
rate(disk_io_weighted_seconds_total[5m])

# Whole disks only, without partitions, loop and device-mapper devices
rate(disk_read_bytes_total{device=~"sd[a-z]+|nvme[0-9]+n[0-9]+"}[5m])
```

## Caveats

- **`disk_used_percent` is not `used / total`.** Like `df`, it is used space
  divided by used plus available space. Space reserved for root (5% by default
  on ext4) is left out, so a filesystem can reach 100% while
  `disk_used_bytes` is still below `disk_total_bytes`.
- **Only some filesystem types are included.** The exporter keeps `ext2`,
  `ext3`, `ext4`, `xfs`, `btrfs`, `zfs`, `vfat`, `exfat`, `ntfs`, `apfs` and
  `hfs`. Pseudo filesystems such as `tmpfs` and `proc` are skipped. NFS, CIFS
  and overlay mounts don't show up either; for NFS, see [nfs.md](nfs.md).
- **Bind mounts show up as separate series.** A filesystem mounted at two
  places has two `mountpoint` series with the same values. Don't sum space
  over mount points.
- **The mount table is the host's.** It is read from `/proc/1/mountinfo`, or
  from the exporter's own `/proc/self/mountinfo` if that can't be read. A
  mount whose `statfs()` fails is skipped.
- **I/O metrics cover every line of `/proc/diskstats`.** That includes
  partitions (`sda1`), device-mapper (`dm-0`), software RAID (`md0`) and
  `loop` devices. A partition's I/O is also counted in its disk, so summing
  over all devices counts it twice. Devices whose counters are all zero are
  left out.

## Metrics

### disk_total_bytes

Gauge. Size of the filesystem in bytes.

### disk_used_bytes

Gauge. Space used on the filesystem in bytes.

### disk_used_percent

Gauge. Space used in percent, computed like `df`. See the caveat above.

### disk_reads_completed_total

Counter. Read requests completed. `rate()` gives reads/s (iostat `r/s`).

### disk_read_merged_total

Counter. Read requests merged with an adjacent request before they were sent
to the disk. `rate()` gives iostat `rrqm/s`.

### disk_writes_completed_total

Counter. Write requests completed. `rate()` gives writes/s (iostat `w/s`).

### disk_write_merged_total

Counter. Write requests merged with an adjacent request before they were sent
to the disk. `rate()` gives iostat `wrqm/s`.

### disk_read_bytes_total

Counter. Bytes read. `rate()` gives bytes/s.

### disk_written_bytes_total

Counter. Bytes written. `rate()` gives bytes/s.

### disk_read_time_seconds_total

Counter. Total time read requests took, in seconds, summed over all requests.
Divide its `rate()` by the read rate to get the average read latency
(iostat `r_await`).

### disk_write_time_seconds_total

Counter. Total time write requests took, in seconds, summed over all
requests. Divide its `rate()` by the write rate to get the average write
latency (iostat `w_await`).

### disk_io_time_seconds_total

Counter. Time the device had at least one request in flight, in seconds.
`rate()` times 100 gives iostat `%util`.

### disk_io_weighted_seconds_total

Counter. Time spent doing I/O, weighted by the number of requests in flight,
in seconds. `rate()` gives the average queue length (iostat `aqu-sz`).

### disk_io_in_progress

Gauge. Requests in flight at the moment of the scrape.
