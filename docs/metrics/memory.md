# Memory & swap

How much physical memory and swap the machine is using. Memory comes from
`/proc/meminfo`; swap comes from the `sysinfo(2)` system call. For memory
per user or process, see [user.md](user.md) and [process.md](process.md).

## Common queries

```promql
# Fraction of memory still available for new allocations
memory_available_bytes / memory_total_bytes

# Hosts with less than 10% memory available
memory_available_bytes / memory_total_bytes < 0.1

# Fraction of swap in use (no result on hosts without swap)
swap_used_bytes / (swap_total_bytes > 0)

# Who is using swap
topk(10, user_swap_used_bytes)
```

## Caveats

- **Used means "not available", so it excludes cache.** `memory_used_bytes`
  is total minus `MemAvailable`. Page cache and other memory the kernel can
  reclaim count as available, not used. It will not match the `used`
  column of `free`.
- **Hosts without swap still report swap.** Both swap metrics are 0. There
  is no swap percentage metric; divide as in the query above.

## Metrics

### memory_total_bytes

Gauge. Total physical memory in bytes (`MemTotal`).

### memory_used_bytes

Gauge. Physical memory in use, in bytes: `memory_total_bytes` minus
`memory_available_bytes`.

### memory_available_bytes

Gauge. Memory that can be given to new allocations without swapping, in
bytes (`MemAvailable`). This includes page cache the kernel can drop.

### memory_used_percent

Gauge. `memory_used_bytes` as a percentage of `memory_total_bytes`, from 0
to 100.

### swap_total_bytes

Gauge. Total swap space in bytes.

### swap_used_bytes

Gauge. Swap in use, in bytes: total swap minus free swap.
