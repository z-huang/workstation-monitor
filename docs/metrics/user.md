# User

| Metric | Type | Description |
| --- | --- | --- |
| `user_cpu_percent{uid,user}` | gauge | Total instantaneous CPU usage summed across a user's processes since the previous scrape (100 = one fully busy core). |
| `user_memory_used_bytes{uid,user}` | gauge | Total PSS summed across a user's processes (refreshed in the background every 15s; see process_memory_used_bytes). |
| `user_swap_used_bytes{uid,user}` | gauge | Total swap memory summed across a user's processes. |
| `user_process_count{uid,user}` | gauge | Number of processes owned by a user. |
| `user_threads{uid,user}` | gauge | Total thread count summed across a user's processes. |
| `user_load_1{uid,user}` / `user_load_5` / `user_load_15` | gauge | A user's share of the load average: their runnable (R) and uninterruptible (D) threads, counted every 5s and averaged with the kernel's 1/5/15-minute decay, so the values across users roughly sum to `load_*`. Starts at 0 when the exporter starts; idle users drop out once all three fall below 0.005. |
| `user_nfs_ops_total{uid,user,op}` / `user_nfs_rpc_bytes_total` / `user_nfs_{read,write}_bytes_total` | counter | Per-user NFS activity from eBPF, exited processes included; see [nfs.md](nfs.md#per-process-nfs-ebpf). |
