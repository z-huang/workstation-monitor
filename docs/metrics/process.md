# Process

| Metric | Type | Description |
| --- | --- | --- |
| `process_cpu_percent{pid,process,uid,user}` | gauge | Instantaneous CPU usage since the previous scrape (100 = one fully busy core; may exceed 100 for multi-threaded processes). |
| `process_memory_used_bytes{pid,process,uid,user}` | gauge | Proportional set size (PSS) of a single process. Shared pages are divided among sharers so summing across processes approximates real memory use. Refreshed in the background every 15s (off the scrape path), so values may be up to one refresh old; a new process has no series until its first refresh. |
| `process_swap_used_bytes{pid,process,uid,user}` | gauge | Swap memory used by a single process. |
| `process_threads{pid,process,uid,user}` | gauge | Number of threads in a single process. |
| `process_io_read_bytes_total` / `process_io_write_bytes_total` `{pid,process,uid,user}` | counter | Cumulative storage I/O bytes per process. |
| `process_io_read_ops_total` / `process_io_write_ops_total` `{pid,process,uid,user}` | counter | Cumulative read/write syscalls per process. |
| `process_nfs_ops_total{pid,process,uid,user,op}` / `process_nfs_rpc_bytes_total` / `process_nfs_{read,write}_bytes_total` | counter | Per-process NFS RPCs and bytes from eBPF; see [nfs.md](nfs.md#per-process-nfs-ebpf). |
