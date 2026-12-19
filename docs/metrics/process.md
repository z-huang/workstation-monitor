# Process

Per-process CPU, memory, disk I/O and NFS usage. Use these to find which
process, and whose, is loading the machine. For per-user totals, see
[user.md](user.md).

Every metric on this page has these labels:

| Label | Value |
| --- | --- |
| `pid` | Process ID. |
| `process` | Process name. The kernel truncates names to 15 characters; when that happens, the full name is taken from the command line. The `process_nfs_*` metrics are the exception: they keep the truncated name. |
| `uid` | Real user ID. |
| `user` | User name for `uid`, or empty if it can't be resolved. |

Each pid is its own series. A program that forks workers, such as a PyTorch
DataLoader or `make -j`, shows up as many series. To get one value per
program, use `sum by (process)` or `sum by (user)`.

## Common queries

```promql
# Top 10 processes by CPU (100 = one full core)
topk(10, process_cpu_percent)

# CPU per program, adding up all of its pids
topk(10, sum by (user, process) (process_cpu_percent))

# Top 10 processes by memory
topk(10, process_memory_used_bytes)

# Which processes are reading from or writing to disk, in bytes/s
topk(10, rate(process_io_read_bytes_total[5m]))
topk(10, rate(process_io_write_bytes_total[5m]))

# Everything one user is running
process_cpu_percent{user="alice"}
```

## Caveats

- **CPU is measured since the previous scrape.** The first scrape after a
  process starts reports 0. If two Prometheus servers, or a manual `curl`,
  scrape the same exporter, each scrape only sees the time since the other
  one, so values become noisy. Scrape from one place only.
- **Memory is PSS, and it can be up to 15 s old.** Reading PSS walks the
  page table of each process, which takes seconds on hosts running large
  training jobs. A background loop does this every 15 s. Until a new process
  has been measured once, it has no `process_memory_used_bytes` series. Kernel
  threads report 0.
- **Disk bytes come from the kernel's `/proc/<pid>/io` accounting.** Reads
  are counted when they reach the block layer, so page-cache hits are not
  included, and neither are most NFS reads. Writes are counted when pages are
  dirtied, so writes to NFS are included. For NFS traffic per process, see
  [nfs.md](nfs.md#per-process-nfs-ebpf).
- **Op counts include every read/write syscall,** including those on pipes and
  sockets, so they overstate disk IOPS for programs that mostly do network or
  pipe I/O.
- **Name clash with Go's standard metrics.** The exporter also exposes the
  standard `process_cpu_seconds_total`, `process_resident_memory_bytes`, and
  similar metrics. Those describe the exporter itself and have no `pid` label.
  Every metric on this page has one.

## Metrics

### process_cpu_percent

Gauge. CPU usage since the previous scrape. 100 means one fully busy core, so
a multi-threaded process can go above 100.

### process_memory_used_bytes

Gauge. Proportional set size (PSS) in bytes. Shared pages are divided among
the processes that share them, so summing over processes gives a realistic
total and doesn't double count. See the caveat above about refresh.

### process_swap_used_bytes

Gauge. Swap used by the process, in bytes (`VmSwap`).

### process_threads

Gauge. Number of threads.

### process_io_read_bytes_total

Counter. Bytes the process caused to be read from storage. Page-cache hits are
not included. Use `rate()` to get bytes/s.

### process_io_write_bytes_total

Counter. Bytes the process caused to be written, counted when pages are
dirtied, so writes to NFS are included. Use `rate()` to get bytes/s.

### process_io_read_ops_total

Counter. Read syscalls the process has made. `rate()` approximates read IOPS.

### process_io_write_ops_total

Counter. Write syscalls the process has made. `rate()` approximates write
IOPS.

### process_nfs_ops_total

Counter. NFS RPCs the process started, by operation (extra label `op`).
Collected with eBPF. See [nfs.md](nfs.md#per-process-nfs-ebpf).

### process_nfs_rpc_bytes_total

Counter. Bytes requested from the NFS server by the `READ` and `WRITE` RPCs
the process started (extra label `op`).

### process_nfs_read_bytes_total

Counter. Bytes the process read with `read()` from files on NFS, page-cache
hits included.

### process_nfs_write_bytes_total

Counter. Bytes the process wrote with `write()` to files on NFS.
