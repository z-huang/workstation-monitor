# GPU

Per-GPU load, memory, temperature, power and clocks, plus which processes and
users are on each GPU. Use these to find idle or overloaded GPUs and who
holds GPU memory. The data comes from NVML, the NVIDIA library that
`nvidia-smi` is built on, and from `/proc` for the host side of GPU
processes. For host CPU and memory per process or user, see
[process.md](process.md) and [user.md](user.md).

Requires the NVIDIA driver. On a host without it there are no `gpu_` metrics
at all. In Docker, run with `--gpus all` so NVML is available in the
container.

Every metric about a GPU has these labels:

| Label | Value |
| --- | --- |
| `index` | GPU index as NVML enumerates it, the same index `nvidia-smi` shows. |
| `uuid` | GPU UUID, stable across reboots and driver reloads. |

Metrics about a process on a GPU (`gpu_process_*`) add these:

| Label | Value |
| --- | --- |
| `pid` | Process ID. |
| `process` | Process name as NVML reports it. |
| `uid` | Real user ID of the process owner. |
| `user` | User name for `uid`, or empty if it can't be resolved. |
| `type` | `compute` (CUDA) or `graphics`. Not on the four `*_utilization_percent` metrics. |

## Common queries

```promql
# GPUs that have been idle for the last hour
avg_over_time(gpu_utilization_percent[1h]) < 5

# GPUs whose memory is mostly taken but that do little work
(gpu_memory_used_bytes / gpu_memory_total_bytes > 0.5)
  and avg_over_time(gpu_utilization_percent[30m]) < 5

# Which users hold the most GPU memory, across all GPUs of a host
topk(10, gpu_user_memory_used_bytes)

# GPU memory per user on each GPU
sum by (instance, index, user) (gpu_process_memory_used_bytes)

# Processes that hold GPU memory but use no SM time
gpu_process_memory_used_bytes
  and on (instance, index, pid) (gpu_process_sm_utilization_percent == 0)

# Command line of everything running on GPU 0
gpu_process_info{index="0"}

# GPU processes running for more than 7 days
gpu_process_running_seconds > 7 * 86400

# Hot GPUs, and GPUs close to their power limit
gpu_temperature_celsius > 85
gpu_power_draw_watts / gpu_power_limit_watts > 0.95
```

## Caveats

- **`index` is not always the CUDA device number.** By default CUDA orders
  devices fastest first, while NVML uses PCI bus order. Inside a job,
  `CUDA_VISIBLE_DEVICES` renumbers devices too. Use `uuid` to match a GPU
  exactly.
- **Unsupported readings are left out.** When NVML can't read a value on a
  GPU, for example fan speed on a fanless server card, that series is
  missing instead of 0.
- **Per-process utilization comes from NVML samples.** The four
  `gpu_process_*_utilization_percent` metrics use the newest sample NVML
  holds for each process. A process with no sample has no series.
- **Host-side process metrics need `/proc`.** `gpu_process_info`,
  `gpu_process_cpu_percent`, `gpu_process_rss_memory_bytes`,
  `gpu_process_host_memory_percent` and `gpu_process_running_seconds` are
  missing when the process has exited or the exporter can't see it, for
  example in a container without `--pid=host`. The same applies to `uid` and
  `user`, which are then empty.
- **CPU is measured since the previous scrape,** like `process_cpu_percent`.
  See the caveat in [process.md](process.md#caveats).
- **`gpu_user_memory_used_bytes` only counts processes with a known owner.**
  Memory of processes whose uid can't be read is left out of the per-user
  total.

## Metrics

### gpu_info

Gauge. Always 1. Extra label `name`, the GPU model name, for example
`NVIDIA RTX A6000`.

### gpu_temperature_celsius

Gauge. GPU core temperature in degrees Celsius.

### gpu_utilization_percent

Gauge. Percent of time over the last sample period that one or more kernels
ran on the GPU, from 0 to 100.

### gpu_memory_utilization_percent

Gauge. Percent of time over the last sample period that GPU memory was being
read or written, from 0 to 100. This is memory bandwidth use, not how much
memory is allocated. For that, see `gpu_memory_used_bytes`.

### gpu_memory_total_bytes

Gauge. Total GPU memory in bytes.

### gpu_memory_used_bytes

Gauge. Allocated GPU memory in bytes.

### gpu_memory_free_bytes

Gauge. Free GPU memory in bytes.

### gpu_power_draw_watts

Gauge. Current power draw in watts.

### gpu_power_limit_watts

Gauge. The power limit the driver enforces, in watts.

### gpu_fan_speed_percent

Gauge. Fan speed as a percent of its maximum. Missing on GPUs without a fan.

### gpu_clock_sm_mhz

Gauge. Current streaming multiprocessor (SM) clock in MHz.

### gpu_clock_memory_mhz

Gauge. Current memory clock in MHz.

### gpu_process_memory_used_bytes

Gauge. GPU memory used by the process on this GPU, in bytes. Missing when
NVML can't report it.

### gpu_process_sm_utilization_percent

Gauge. The process's share of SM time on this GPU, in percent. No `type`
label.

### gpu_process_memory_utilization_percent

Gauge. The process's share of memory controller time on this GPU, in
percent. No `type` label.

### gpu_process_encoder_utilization_percent

Gauge. The process's use of the video encoder on this GPU, in percent. No
`type` label.

### gpu_process_decoder_utilization_percent

Gauge. The process's use of the video decoder on this GPU, in percent. No
`type` label.

### gpu_process_info

Gauge. Always 1. Extra labels: `status`, the process state (`running`,
`sleeping`, `disk-sleep`, `zombie` and so on), and `command`, the full
command line, cut to 512 characters. If the command line is empty, the
process name is used.

### gpu_process_cpu_percent

Gauge. Host CPU usage of the process since the previous scrape. 100 means one
fully busy core.

### gpu_process_rss_memory_bytes

Gauge. Host resident set size (RSS) of the process, in bytes. Unlike
`process_memory_used_bytes`, shared pages are counted in full.

### gpu_process_host_memory_percent

Gauge. Host RSS of the process as a percent of system RAM.

### gpu_process_running_seconds

Gauge. Seconds since the process started.

### gpu_user_memory_used_bytes

Gauge. GPU memory used by all processes of a user, summed over all GPUs of
the host, in bytes. Labels are only `uid` and `user`.
