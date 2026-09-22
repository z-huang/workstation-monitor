# Host

| Metric | Type | Description |
| --- | --- | --- |
| `host_uptime_seconds` | gauge | Time since boot. |
| `host_info{hostname,os,platform,platform_version,kernel_version,architecture,cpu_model,cuda_version}` | gauge | Host metadata, always 1. `cuda_version` comes from NVML (fallback: nvidia-smi); empty when no NVIDIA driver. |
