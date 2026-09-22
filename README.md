# workstation-monitor

A Prometheus exporter that reports system metrics (CPU, memory, disk,
load average, network, host info) for the machine it runs on.

## Run

```sh
make run
# or
go run ./cmd/workstation-monitor --web.listen-address=:9505
```

Metrics are then available at `http://localhost:9505/metrics`.

### Flags

| Flag | Default | Description |
| --- | --- | --- |
| `--web.listen-address` | `:9505` | Address to listen on for HTTP requests. |
| `--web.telemetry-path` | `/metrics` | Path under which to expose metrics. |

## Metrics

| Metric | Type | Description |
| --- | --- | --- |
| `cpu_usage_percent{cpu}` | gauge | Per-core CPU usage percentage. |
| `cpu_count` | gauge | Number of logical CPUs. |
| `cpu_physical_cores` | gauge | Number of physical CPU cores. |
| `memory_total_bytes` | gauge | Total physical memory. |
| `memory_used_bytes` | gauge | Used physical memory. |
| `memory_available_bytes` | gauge | Memory available for new allocations. |
| `memory_used_percent` | gauge | Percentage of memory in use. |
| `swap_total_bytes` / `swap_used_bytes` | gauge | Swap memory stats. |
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
| `load_1` / `load_5` / `load_15` | gauge | Load averages. |
| `network_receive_bytes_total{interface}` | counter | Bytes received. |
| `network_transmit_bytes_total{interface}` | counter | Bytes transmitted. |
| `network_receive_packets_total{interface}` | counter | Packets received. |
| `network_transmit_packets_total{interface}` | counter | Packets transmitted. |
| `network_receive_errors_total{interface}` | counter | Receive errors. |
| `network_transmit_errors_total{interface}` | counter | Transmit errors. |
| `network_receive_drop_total{interface}` | counter | Inbound packets dropped. |
| `network_transmit_drop_total{interface}` | counter | Outbound packets dropped. |
| `host_uptime_seconds` | gauge | Time since boot. |
| `host_info{hostname,os,platform,platform_version,kernel_version,architecture,cpu_model,cuda_version}` | gauge | Host metadata, always 1. `cuda_version` comes from NVML (fallback: nvidia-smi); empty when no NVIDIA driver. |
| `temperature_celsius{chip,sensor}` | gauge | Current hardware sensor temperature (°C). Duplicate chip names (e.g. dual-socket coretemp) get a `.N` suffix. |
| `temperature_high_celsius{chip,sensor}` | gauge | High threshold for a sensor (°C; 0 if unknown). |
| `temperature_critical_celsius{chip,sensor}` | gauge | Critical threshold for a sensor (°C; 0 if unknown). |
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
| `gpu_process_cpu_percent{index,uuid,pid,process,uid,user,type}` | gauge | Host CPU usage percentage of a GPU process. |
| `gpu_process_rss_memory_bytes{index,uuid,pid,process,uid,user,type}` | gauge | Host resident memory used by a GPU process. |
| `gpu_process_host_memory_percent{index,uuid,pid,process,uid,user,type}` | gauge | Host memory usage of a GPU process as a percentage of system RAM. |
| `gpu_process_running_seconds{index,uuid,pid,process,uid,user,type}` | gauge | Wall time since a GPU process started. |
| `gpu_user_memory_used_bytes{uid,user}` | gauge | GPU memory used by a user across all GPUs. |
| `user_cpu_percent{uid,user}` | gauge | Total CPU usage summed across a user's processes. |
| `user_memory_used_bytes{uid,user}` | gauge | Total resident memory summed across a user's processes. |
| `user_swap_used_bytes{uid,user}` | gauge | Total swap memory summed across a user's processes. |
| `user_process_count{uid,user}` | gauge | Number of processes owned by a user. |
| `user_threads{uid,user}` | gauge | Total thread count summed across a user's processes. |
| `process_cpu_percent{pid,process,uid,user}` | gauge | CPU usage percentage of a single process. |
| `process_memory_used_bytes{pid,process,uid,user}` | gauge | Resident memory used by a single process. |
| `process_swap_used_bytes{pid,process,uid,user}` | gauge | Swap memory used by a single process. |
| `process_threads{pid,process,uid,user}` | gauge | Number of threads in a single process. |
| `process_io_read_bytes_total` / `process_io_write_bytes_total` `{pid,process,uid,user}` | counter | Cumulative storage I/O bytes per process. |
| `process_io_read_ops_total` / `process_io_write_ops_total` `{pid,process,uid,user}` | counter | Cumulative read/write syscalls per process. |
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
| `scrape_collector_duration_seconds{collector}` | gauge | Time spent per collector. |
| `scrape_collector_success{collector}` | gauge | 1 if a collector succeeded, else 0. |

Standard Go runtime and process metrics (`go_*`, `process_*`) are also
exposed.

## Install as a systemd service

```sh
sudo make install-service
```

This builds the binary, installs it to `/usr/local/bin/workstation-monitor`,
installs the unit at `/etc/systemd/system/workstation-monitor.service`, then
enables and starts it. The service runs as `root` because the GPU, per-user,
and per-process collectors need to read other users' `/proc` entries and the
NVIDIA driver state.

```sh
sudo systemctl status workstation-monitor
journalctl -u workstation-monitor -f
```

To remove it:

```sh
sudo make uninstall-service uninstall
```

## Docker

```sh
make docker-build
docker run -d --name workstation-monitor \
  --pid=host \
  --gpus all \
  -v /proc:/host/proc:ro \
  -v /sys:/host/sys:ro \
  -p 9505:9505 \
  workstation-monitor:latest
```

> Note: metrics are read via gopsutil, which reads from `/proc` and
> `/sys` on Linux. When containerized, run with `--pid=host` (or set
> `HOST_PROC`/`HOST_SYS` env vars pointing at the mounted paths) so the
> exporter reports the *host's* metrics rather than the container's.

> Note: GPU metrics are read via NVML (`libnvidia-ml.so`), which the
> [NVIDIA Container Toolkit](https://github.com/NVIDIA/nvidia-container-toolkit)
> injects into the container when run with `--gpus all`. Without it, the
> `gpu` collector finds no driver and silently reports nothing.

## Prometheus scrape config

```yaml
scrape_configs:
  - job_name: workstation-monitor
    static_configs:
      - targets: ["localhost:9505"]
```
