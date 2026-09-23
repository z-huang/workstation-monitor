# GPU

| Metric | Type | Description |
| --- | --- | --- |
| `gpu_info{index,uuid,name}` | gauge | GPU metadata, always 1. |
| `gpu_temperature_celsius{index,uuid}` | gauge | GPU temperature. |
| `gpu_utilization_percent{index,uuid}` | gauge | GPU compute utilization. |
| `gpu_memory_utilization_percent{index,uuid}` | gauge | GPU memory controller utilization. |
| `gpu_memory_total_bytes` / `gpu_memory_used_bytes` / `gpu_memory_free_bytes` `{index,uuid}` | gauge | GPU memory stats. |
| `gpu_power_draw_watts` / `gpu_power_limit_watts` `{index,uuid}` | gauge | GPU power draw and enforced limit. |
| `gpu_fan_speed_percent{index,uuid}` | gauge | GPU fan speed. |
| `gpu_clock_sm_mhz` / `gpu_clock_memory_mhz` `{index,uuid}` | gauge | GPU clock speeds. |
| `gpu_process_sm_utilization_percent` / `gpu_process_memory_utilization_percent` `{index,uuid,pid,process,uid,user}` | gauge | Per-process SM and memory-controller utilization. |
| `gpu_process_encoder_utilization_percent` / `gpu_process_decoder_utilization_percent` `{index,uuid,pid,process,uid,user}` | gauge | Per-process video encoder and decoder utilization. |
| `gpu_process_memory_used_bytes{index,uuid,pid,process,uid,user,type}` | gauge | GPU memory used by a process. |
| `gpu_process_info{index,uuid,pid,process,uid,user,type,status,command}` | gauge | GPU process host metadata (status, cmdline); value is always 1. `command` is truncated to 512 runes. |
| `gpu_process_cpu_percent{index,uuid,pid,process,uid,user,type}` | gauge | Instantaneous host CPU usage of a GPU process since the previous scrape (100 = one fully busy core). |
| `gpu_process_rss_memory_bytes{index,uuid,pid,process,uid,user,type}` | gauge | Host resident memory used by a GPU process. |
| `gpu_process_host_memory_percent{index,uuid,pid,process,uid,user,type}` | gauge | Host memory usage of a GPU process as a percentage of system RAM. |
| `gpu_process_running_seconds{index,uuid,pid,process,uid,user,type}` | gauge | Wall time since a GPU process started. |
| `gpu_user_memory_used_bytes{uid,user}` | gauge | GPU memory used by a user across all GPUs. |
