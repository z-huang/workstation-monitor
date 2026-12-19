# CPU

How busy each CPU core is, and how many cores the machine has. Usage comes
from `/proc/stat`; the core counts come from `/proc/cpuinfo` and
`/sys/devices/system/cpu`. For which user or process is using the CPU, see
[user.md](user.md) and [process.md](process.md).

## Common queries

```promql
# Average usage across all cores, in percent
avg(cpu_usage_percent)

# Number of cores in use (2.5 = two and a half cores fully busy)
sum(cpu_usage_percent) / 100

# Cores that are nearly saturated
count(cpu_usage_percent > 90)

# Logical CPUs per physical core (2 means SMT / Hyper-Threading is on)
cpu_count / cpu_physical_cores
```

## Caveats

- **Usage is measured since the previous scrape.** The first scrape after
  the exporter starts covers the time since startup. A manual `curl` or a
  second Prometheus server shortens the window for the next scrape, so
  values become noisy. Scrape from one place only.
- **I/O wait counts as idle.** A core whose processes are blocked on disk
  or NFS shows low usage. Such processes do raise the load average; see
  [load.md](load.md).
- **The `cpu` label is a position, not a CPU ID.** It is the index of the
  core in `/proc/stat`, starting at 0. This matches the kernel's CPU number
  unless some CPUs are offline.

## Metrics

### cpu_usage_percent

Gauge. Usage of one logical core since the previous scrape, from 0 to 100.
Busy time is everything except idle and I/O wait. Extra label `cpu`: the
core's index, starting at 0.

### cpu_count

Gauge. Number of logical CPUs (hardware threads) listed in `/proc/cpuinfo`.

### cpu_physical_cores

Gauge. Number of physical cores, summed over all sockets. Hardware threads
that share a core are counted once.
