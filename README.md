# workstation-monitor

A Prometheus exporter that reports system metrics (CPU, memory, disk,
load average, network, host info) for the machine it runs on.

## Run

```sh
make run
# or
go run ./cmd/workstation-monitor
```

When the listen host is omitted (default `:9505`), the process binds to a
private IPv4 on the machine (e.g. `172.16.131.22:9505`), not all interfaces.
Pass an explicit host to override (`0.0.0.0:9505`, `127.0.0.1:9505`, …).

### Flags

| Flag | Default | Description |
| --- | --- | --- |
| `--web.listen-address` | `:9505` | Address to listen on. Missing host → private IPv4. |
| `--web.telemetry-path` | `/metrics` | Path under which to expose metrics. |
| `--web.allowed-source-ips` | *(empty)* | Comma-separated allowed client IPs or CIDRs (e.g. `127.0.0.1,10.0.0.0/8`). Empty allows all. |

## Metrics

Metrics are documented by category under [docs/metrics/](docs/metrics/):

| Category | Page |
| --- | --- |
| CPU | [cpu.md](docs/metrics/cpu.md) |
| Memory & swap | [memory.md](docs/metrics/memory.md) |
| Disk | [disk.md](docs/metrics/disk.md) |
| SMART | [smart.md](docs/metrics/smart.md) |
| Load | [load.md](docs/metrics/load.md) |
| Network | [network.md](docs/metrics/network.md) |
| Host | [host.md](docs/metrics/host.md) |
| Temperature | [temperature.md](docs/metrics/temperature.md) |
| GPU | [gpu.md](docs/metrics/gpu.md) |
| User | [user.md](docs/metrics/user.md) |
| Process | [process.md](docs/metrics/process.md) |
| NFS | [nfs.md](docs/metrics/nfs.md) |
| XFS quota | [xfsquota.md](docs/metrics/xfsquota.md) |
| ext4 quota | [ext4quota.md](docs/metrics/ext4quota.md) |
| Scrape | [scrape.md](docs/metrics/scrape.md) |

Standard Go runtime and process metrics (`go_*`, `process_*`) are also
exposed.

## Install as a systemd service

```sh
sudo make install-service
```

This builds the binary, installs it to `/usr/local/bin/workstation-monitor`,
installs the unit at `/etc/systemd/system/workstation-monitor.service`, then
enables and starts it. The service runs as `root` because the GPU, SMART,
per-user, and per-process collectors need to read other users' `/proc`
entries, raw disk devices, and the NVIDIA driver state.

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

[`tui/`](tui/) is a Rust terminal UI (`fleet-tui`) that queries Prometheus and shows:

- **Left:** Hosts table (CPU / Mem progress bars, Load 1m, uptime) + GPU stacked memory bars
- **Right:** last-1h per-user charts — GPU memory, CPU %, system Memory (top 6 users; Name / Last legend)

```sh
cd tui
cargo run --release
# or
cargo run --release -- --prometheus-url http://192.168.204.14:9090 --job workstation --refresh 5
```

| Flag / env | Default | Description |
| --- | --- | --- |
| `--prometheus-url` / `PROMETHEUS_URL` | `http://localhost:9090` | Prometheus base URL |
| `--job` | `workstation` | Scrape job name (must match Prometheus) |
| `--refresh` | `5` | Refresh interval in seconds |

Keys: `Tab` focus Hosts/GPU · `↑`/`↓` or `j`/`k` move/scroll · `Space`/`Enter` select host · `a` select all / clear (Hosts focus) · `r` refresh · `q` quit

Empty selection shows all hosts; with hosts selected, GPU bars and user charts filter to those hosts only.
