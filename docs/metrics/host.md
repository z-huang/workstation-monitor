# Host

| Metric | Type | Description |
| --- | --- | --- |
| `host_uptime_seconds` | gauge | Time since boot. |
| `host_reboot_required` | gauge | 1 if `/var/run/reboot-required` exists (Debian/Ubuntu packages such as the kernel or libc were upgraded and need a reboot), else 0. Always 0 on distros that don't use this file. |
| `host_info{hostname,os,platform,platform_version,os_pretty_name,kernel_version,architecture,cpu_model,cuda_version}` | gauge | Host metadata, always 1. `os_pretty_name` is `PRETTY_NAME` from `/etc/os-release` (e.g. `Ubuntu 24.04.4 LTS`). `cuda_version` comes from NVML (fallback: nvidia-smi); empty when no NVIDIA driver. |
