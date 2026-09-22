# Process

| Metric | Type | Description |
| --- | --- | --- |
| `process_cpu_percent{pid,process,uid,user}` | gauge | CPU usage percentage of a single process. |
| `process_memory_used_bytes{pid,process,uid,user}` | gauge | Resident memory used by a single process. |
| `process_swap_used_bytes{pid,process,uid,user}` | gauge | Swap memory used by a single process. |
| `process_threads{pid,process,uid,user}` | gauge | Number of threads in a single process. |
| `process_io_read_bytes_total` / `process_io_write_bytes_total` `{pid,process,uid,user}` | counter | Cumulative storage I/O bytes per process. |
| `process_io_read_ops_total` / `process_io_write_ops_total` `{pid,process,uid,user}` | counter | Cumulative read/write syscalls per process. |
