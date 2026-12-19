# workstation-monitor

A Prometheus exporter for shared Linux workstations. Besides host metrics
(CPU, memory, disk, network, temperature), it reports per-user and
per-process usage of CPU, memory, GPU and NFS, plus disk health (SMART,
MegaRAID), quotas and pending updates.

![What workstation-monitor collects and where it goes](docs/overview.svg)

## Requirements

Linux only. It works best on **Debian and Ubuntu**. It runs on other
distributions too, but two features rely on Debian tooling and are missing
there:

- `apt_upgrades_pending` and `apt_security_upgrades_pending` need `apt-get`;
  without it these metrics are absent.
- `host_reboot_required` reads `/var/run/reboot-required`, which only
  Debian and Ubuntu create, so elsewhere it is always 0.

Some collectors need extra software; without it they report nothing and the
rest keep working:

| Feature | Needs |
| --- | --- |
| GPU metrics | NVIDIA driver (NVML) |
| SMART | `smartctl` (smartmontools) |
| MegaRAID | `storcli` or `storcli64` |
| Per-process NFS | A kernel with BTF (`/sys/kernel/btf/vmlinux`), 5.5 or newer |
| Other users' processes, SMART, MegaRAID, quota, per-process NFS | Running as root (the systemd service does) |

## Run

```sh
make run
# or
go run ./cmd/workstation-monitor
```

When the listen host is omitted (default `:9505`), the process binds to a
private IPv4 on the machine (e.g. `10.0.0.5:9505`), not all interfaces.
Pass an explicit host to override (`0.0.0.0:9505`, `127.0.0.1:9505`, …).

### Flags

| Flag | Default | Description |
| --- | --- | --- |
| `--web.listen-address` | `:9505` | Address to listen on. Missing host → private IPv4. |
| `--web.telemetry-path` | `/metrics` | Path under which to expose metrics. |
| `--web.allowed-source-ips` | *(empty)* | Comma-separated allowed client IPs or CIDRs (e.g. `127.0.0.1,10.0.0.0/8`). Empty allows all. |

## Metrics

See [docs/metrics/](docs/metrics/README.md) for every metric, grouped by area,
with example queries and caveats. Some starting points:

- Which user or process is using the CPU, memory or GPU:
  [user.md](docs/metrics/user.md), [process.md](docs/metrics/process.md),
  [gpu.md](docs/metrics/gpu.md)
- Who is loading the NAS: [nfs.md](docs/metrics/nfs.md#per-process-nfs-ebpf)
- Whether a disk is filling up or failing: [disk.md](docs/metrics/disk.md),
  [smart.md](docs/metrics/smart.md), [megaraid.md](docs/metrics/megaraid.md)

A Grafana dashboard built on these metrics, with made-up hosts, users and
values:

![Grafana dashboard with per-user CPU, GPU memory, NFS RPCs and memory, and host and filesystem tables](docs/dashboard.png)

## Install as a systemd service

```sh
sudo make install-service
```

This builds the binary, installs it to `/usr/local/bin/workstation-monitor`,
installs the unit at `/etc/systemd/system/workstation-monitor.service`, then
enables and starts it. The service runs as `root` because the GPU, SMART,
MegaRAID, per-user, and per-process collectors need to read other users'
`/proc` entries, raw disk devices, the RAID controller, and the NVIDIA driver
state.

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
  - job_name: workstation
    static_configs:
      - targets: ["localhost:9505"]
```

## Fleet TUI

[`tui/`](tui/) is a Rust terminal UI (`wsmon`) that queries Prometheus and shows:

- **Left:** Hosts table (CPU / Mem progress bars, Load 1m, uptime) + GPU stacked memory bars
- **Right:** last-1h per-user charts — GPU memory, CPU %, system Memory (top 6 users; Name / Last legend)

All settings are fixed at **compile time** (there are no CLI flags or runtime env vars). Override the defaults by setting env vars when building:

```sh
cd tui
cargo build --release
# or
FLEET_PROMETHEUS_URL=http://10.0.0.1:9090 \
FLEET_JOB=workstation \
FLEET_SELECTORS=machine_type=workstation,site=lab \
FLEET_REFRESH_SECS=5 \
  cargo build --release
./target/release/wsmon
```

Or from the repo root: `make tui` builds it to `bin/wsmon` (the same `FLEET_*` env vars apply), and `make run-tui` builds and runs it.

Selectors become PromQL matchers on every query, e.g. `up{job="workstation",machine_type="workstation"}`.

| Build-time env | Default | Description |
| --- | --- | --- |
| `FLEET_PROMETHEUS_URL` | `http://localhost:9090` | Prometheus base URL |
| `FLEET_JOB` | `workstation` | Scrape job name (must match Prometheus) |
| `FLEET_SELECTORS` | _(none)_ | Extra `KEY=VALUE` label matchers, comma-separated |
| `FLEET_MIN_UID` | `10000` | Only show users with uid >= this value (GPU bars, legends and user charts) |
| `FLEET_REFRESH_SECS` | `5` | Refresh interval in seconds |

Keys: `Tab`/`Shift+Tab` cycle focus Hosts → GPU → the three user charts · `↑`/`↓` or `j`/`k` move/scroll (on a chart: its legend) · `Space` select host · `Enter` host detail page (CPU / load / memory / swap / network history; `Esc` back, `↑`/`↓` prev/next host) · `a` select all / clear (Hosts focus) · click a Hosts column header to sort (again to reverse) · `q` quit

Empty selection shows all hosts; with hosts selected, GPU bars and user charts filter to those hosts only.
