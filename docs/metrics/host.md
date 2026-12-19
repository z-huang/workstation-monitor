# Host

Uptime, whether the host needs a reboot, and what it is running: OS,
kernel, CPU model and CUDA version. Most of this comes from `uname`,
`/etc/os-release`, `/proc/cpuinfo` and the `sysinfo(2)` system call. For
pending package updates, see [apt.md](apt.md).

## Common queries

```promql
# Hosts waiting for a reboot after an upgrade
host_reboot_required == 1

# Uptime in days
host_uptime_seconds / 86400

# Hosts that rebooted in the last hour
host_uptime_seconds < 3600

# How many hosts run each kernel
count by (kernel_version) (host_info)

# Add the host name to another metric
load_1 * on (instance) group_left (hostname) host_info
```

## Caveats

- **`host_reboot_required` only works on Debian and Ubuntu.** It checks for
  `/var/run/reboot-required`, which their package hooks create when an
  upgrade (kernel, libc, microcode, ...) needs a reboot, and which is
  removed at boot. Other distributions never create the file, so the
  value is always 0 there.
- **`cuda_version` is the driver's CUDA version,** the newest CUDA version
  the installed NVIDIA driver supports. It is not the version of a CUDA
  toolkit installed on the host. It is empty when there is no NVIDIA
  driver.
- **`host_info` starts a new series when a label changes,** for example
  after a kernel upgrade and reboot. Aggregate with `max` or `count` if
  you graph it over time.

## Metrics

### host_uptime_seconds

Gauge. Time since the host booted, in whole seconds.

### host_reboot_required

Gauge. 1 if `/var/run/reboot-required` exists, else 0. See the caveat above.

### host_info

Gauge. Always 1. The information is in the labels:

| Label | Value |
| --- | --- |
| `hostname` | Host name. |
| `os` | Operating system, e.g. `linux`. |
| `platform` | Distribution, e.g. `ubuntu`. |
| `platform_version` | Distribution version, e.g. `24.04`. |
| `os_pretty_name` | `PRETTY_NAME` from `/etc/os-release`, e.g. `Ubuntu 24.04.4 LTS`. Empty if missing. |
| `kernel_version` | Kernel release, e.g. `6.8.0-142-generic`. |
| `architecture` | Machine architecture from `uname -m`, e.g. `x86_64` or `aarch64`. |
| `cpu_model` | CPU model name. Chips that mix core types list each type in core order, joined by ` + `, e.g. `Cortex-A725 + Cortex-X925`. An ARM core not known to the exporter shows as vendor and part number, e.g. `ARM 0xfff`. Empty if unavailable. |
| `cuda_version` | Newest CUDA version the NVIDIA driver supports, e.g. `12.4`. Read from NVML, or from `nvidia-smi` if NVML is unavailable. Empty without an NVIDIA driver. |
