# User

Per-user CPU, memory, load and NFS usage. Use these to see which user is
loading the machine. Each value is the sum over that user's processes; to
see which processes, use [process.md](process.md).

Every metric on this page has these labels:

| Label | Value |
| --- | --- |
| `uid` | Real user ID. |
| `user` | User name for `uid`. |

Uids that don't resolve to a local user, such as uids from inside a
container, are left out of every metric here except the `user_nfs_*` ones,
which keep them with `user=""`.

## Common queries

```promql
# Top 5 users by CPU (100 = one full core)
topk(5, user_cpu_percent)

# Top 5 users by memory
topk(5, user_memory_used_bytes)

# Each user's share of the host's 1-minute load average
user_load_1 / ignoring(uid, user) group_left load_1

# Who is hitting the NAS with metadata operations (ls, stat, small files)
topk(10, sum by (instance, user) (rate(user_nfs_ops_total[5m])))

# Who is making the NAS read the most, in bytes/s
topk(10, sum by (instance, user) (rate(user_nfs_rpc_bytes_total{op="READ"}[5m])))
```

## Caveats

- **CPU and memory come from the same pass as the per-process metrics,** so
  the caveats in [process.md](process.md#caveats) apply: CPU is measured
  since the previous scrape, and memory is PSS that can be up to 15 s old.
  A process that has not been measured yet adds 0 to
  `user_memory_used_bytes`.
- **Load counts threads waiting on I/O, not only CPU.** Like the kernel's
  load average, `user_load_*` counts threads that are runnable (R) or in
  uninterruptible sleep (D). A user whose jobs are stuck on a slow NFS server
  can have a high load with almost no CPU.
- **Load starts at 0 when the exporter starts.** It is a decaying average,
  so after a restart it takes a few minutes (for `user_load_1`) up to about
  an hour (for `user_load_15`) to catch up. A user drops out once all three
  values fall below 0.005.
- **Kernel threads belong to root.** They count towards root's
  `user_process_count`, `user_threads` and load, and NFS writeback done by
  kernel threads is counted under `uid="0"`.

## Metrics

### user_cpu_percent

Gauge. CPU usage of all the user's processes since the previous scrape. 100
means one fully busy core.

### user_memory_used_bytes

Gauge. Sum of the proportional set size (PSS) of the user's processes, in
bytes. Shared pages are divided among the processes that share them, so this
doesn't double count. See `process_memory_used_bytes` in
[process.md](process.md#process_memory_used_bytes).

### user_swap_used_bytes

Gauge. Swap used by the user's processes, in bytes.

### user_process_count

Gauge. Number of processes the user owns.

### user_threads

Gauge. Number of threads across the user's processes.

### user_load_1

Gauge. The user's share of the 1-minute load average. Every 5 s the exporter
counts the user's threads that are runnable (R) or in uninterruptible sleep
(D), and averages the counts with the same decay the kernel uses for
`load_1`. Summed over all users, the values roughly add up to `load_1`.

### user_load_5

Gauge. Like `user_load_1`, over 5 minutes.

### user_load_15

Gauge. Like `user_load_1`, over 15 minutes.

### user_nfs_ops_total

Counter. NFS RPCs started by the user's processes, by operation (extra label
`op`). Processes that have exited are included. Collected with eBPF; see
[nfs.md](nfs.md#per-process-nfs-ebpf).

### user_nfs_rpc_bytes_total

Counter. Bytes requested from the NFS server by the `READ` and `WRITE` RPCs
the user's processes started (extra label `op`). Exited processes are
included.

### user_nfs_read_bytes_total

Counter. Bytes the user's processes read with `read()` from files on NFS,
page-cache hits included. Exited processes are included.

### user_nfs_write_bytes_total

Counter. Bytes the user's processes wrote with `write()` to files on NFS.
Exited processes are included.
