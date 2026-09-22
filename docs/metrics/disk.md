# Disk

| Metric | Type | Description |
| --- | --- | --- |
| `disk_total_bytes{mountpoint,fstype}` | gauge | Total disk space. |
| `disk_used_bytes{mountpoint,fstype}` | gauge | Used disk space. |
| `disk_used_percent{mountpoint,fstype}` | gauge | Disk usage percentage. |
| `disk_reads_completed_total{device}` | counter | Cumulative read I/O operations (`rate()` ≈ r/s). |
| `disk_read_merged_total{device}` | counter | Cumulative merged read requests (`rate()` ≈ rrqm/s). |
| `disk_writes_completed_total{device}` | counter | Cumulative write I/O operations (`rate()` ≈ w/s). |
| `disk_write_merged_total{device}` | counter | Cumulative merged write requests (`rate()` ≈ wrqm/s). |
| `disk_read_bytes_total{device}` | counter | Cumulative bytes read (`rate()` ≈ rkB/s × 1024). |
| `disk_written_bytes_total{device}` | counter | Cumulative bytes written (`rate()` ≈ wkB/s × 1024). |
| `disk_read_time_seconds_total{device}` | counter | Cumulative read I/O time (for r_await). |
| `disk_write_time_seconds_total{device}` | counter | Cumulative write I/O time (for w_await). |
| `disk_io_time_seconds_total{device}` | counter | Cumulative time doing I/O (for %util). |
| `disk_io_weighted_seconds_total{device}` | counter | Cumulative weighted I/O time (for await, aqu-sz). |
| `disk_io_in_progress{device}` | gauge | I/O operations currently in progress. |
