# Load

The kernel's load averages, read from `/proc/loadavg`. Load is the average
number of threads that are running, waiting for a CPU, or blocked in
uninterruptible sleep (usually waiting on disk or NFS). For each user's
share of the load, see [user.md](user.md).

## Common queries

```promql
# Load per logical CPU; above 1 means threads are queuing or blocked
load_1 / cpu_count

# Load is high but the CPUs are not busy: threads are likely blocked on I/O
load_5 / cpu_count > 1
  and on (instance) avg by (instance) (cpu_usage_percent) < 50

# Which users make up the load
topk(5, user_load_1)
```

## Caveats

- **Load is not CPU usage.** Threads blocked on disk or NFS count toward
  load but use no CPU. A hung NFS server can push load far above the core
  count while [cpu.md](cpu.md) shows the machine idle.
- **The values are exponentially decayed averages,** not plain means over
  1, 5 or 15 minutes. After a burst, `load_15` keeps rising for a while and
  falls slowly.

## Metrics

### load_1

Gauge. Load average over 1 minute.

### load_5

Gauge. Load average over 5 minutes.

### load_15

Gauge. Load average over 15 minutes.
