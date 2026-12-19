# NFS

Host-wide NFS client stats come from `/proc/net/rpc/nfs`. Per-mount stats
come from `/proc/self/mountstats`.

| Metric | Type | Description |
| --- | --- | --- |
| `nfs_rpcs_total` / `nfs_rpc_retransmissions_total` / `nfs_rpc_authentication_refreshes_total` | counter | Host-wide NFS client RPC stats from `/proc/net/rpc/nfs`. |
| `nfs_connections_total` / `nfs_packets_total{protocol}` | counter | NFS client network stats. |
| `nfs_requests_total{proto,method}` | counter | NFS client procedure calls by NFS version (2/3/4) and method. |
| `mountstats_nfs_age_seconds_total{export,protocol,mountaddr}` | counter | Age of the NFS mount. |
| `mountstats_nfs_{read,write,direct_read,direct_write,total_read,total_write}_bytes_total{export,protocol,mountaddr}` | counter | Per-mount bytes via read()/write(), O_DIRECT, and to/from the server. |
| `mountstats_nfs_{read,write}_pages_total{export,protocol,mountaddr}` | counter | Per-mount pages read/written via mmap. |
| `mountstats_nfs_transport_*{export,protocol,mountaddr}` | counter/gauge | RPC transport stats (sends, receives, binds, connects, backlog/sending/pending queue, bad XIDs, max RPC slots, idle time), summed across `nconnect` connections. |
| `mountstats_nfs_operations_{requests,transmissions,major_timeouts,errors}_total{export,protocol,mountaddr,operation}` | counter | Per-mount, per-NFS-operation request counts (like `nfsiostat`). |
| `mountstats_nfs_operations_{sent,received}_bytes_total{...,operation}` | counter | Per-operation bytes on the wire. |
| `mountstats_nfs_operations_{queue,response,request}_time_seconds_total{...,operation}` | counter | Per-operation cumulative queue / RTT / total execute time (÷ requests = avg latency). |
| `mountstats_nfs_event_*_total{export,protocol,mountaddr}` | counter | NFS client events (revalidates, invalidates, VFS open/lookup/access/fsync, short reads/writes, ...). |

## Per-process NFS (eBPF)

Which process and user is loading the NFS server. Mountstats only gives
per-mount totals, so these come from eBPF programs the exporter attaches at
start:

- `fentry/rpc_run_task` (sunrpc) sees every NFS RPC as it starts, in the
  context of the task that needs it: the process doing a `stat()`, `open()` or
  a `read()` that misses the page cache (readahead included). Async work, such
  as writeback of dirty pages, runs in kernel threads and is counted against
  them (`uid="0"`).
- `fexit/nfs_file_read` / `fexit/nfs_file_write` count the bytes each process
  moves through `read()`/`write()` on NFS files.

The struct offsets the programs follow are read from the running kernel's BTF
(`/sys/kernel/btf/{vmlinux,sunrpc,nfs}`), so no kernel headers are needed on
the host. Loading needs root (the systemd unit runs as root) and a kernel with
BTF; otherwise `nfs_process_tracing_up` is 0 and the metrics below are absent.
All mounts from all NFS servers are counted together.

| Metric | Type | Description |
| --- | --- | --- |
| `nfs_process_tracing_up` | gauge | 1 when the eBPF programs are attached. |
| `process_nfs_ops_total{pid,process,uid,user,op}` | counter | NFS RPCs started by a process, by operation (`GETATTR`, `LOOKUP`, `ACCESS`, `OPEN`, `READ`, `WRITE`, ...). |
| `process_nfs_rpc_bytes_total{pid,process,uid,user,op}` | counter | Bytes requested by the `READ`/`WRITE` RPCs the process started, i.e. what it made the server read or write. |
| `process_nfs_read_bytes_total` / `process_nfs_write_bytes_total` `{pid,process,uid,user}` | counter | Bytes moved by `read()`/`write()` on NFS files (reads include page-cache hits). |
| `user_nfs_ops_total{uid,user,op}` | counter | `process_nfs_ops_total` summed per user, including processes that have exited (monotonic). |
| `user_nfs_rpc_bytes_total{uid,user,op}` | counter | `process_nfs_rpc_bytes_total` summed per user, including exited processes. |
| `user_nfs_read_bytes_total` / `user_nfs_write_bytes_total` `{uid,user}` | counter | `process_nfs_{read,write}_bytes_total` summed per user, including exited processes. |

Useful queries:

```promql
# Who is hitting the NAS with metadata operations (ls, stat, small files)
topk(10, sum by (hostname, user) (rate(user_nfs_ops_total[5m])))
# Who is making the NAS read the most
topk(10, sum by (hostname, user) (rate(user_nfs_rpc_bytes_total{op="READ"}[5m])))
```

To change the BPF program, edit `internal/collector/bpf/nfsproc.bpf.c` and run
`make bpf` (needs docker); the generated `nfsproc_bpfel.{go,o}` are committed so
a normal `go build` needs no clang.
