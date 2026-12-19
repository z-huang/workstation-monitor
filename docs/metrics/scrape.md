# Scrape

Whether each part of the exporter worked, and how long it took. Use these
to tell a broken collector from a quiet machine. The exporter is split
into collectors, one per area: `cpu`, `memory`, `disk`, `smart`,
`megaraid`, `load`, `userload`, `network`, `host`, `apt`, `temperature`,
`quota`, `gpu`, `process`, `processio`, `nfs`, `mountstats` and
`nfsprocess`.

Both metrics have one label, `collector`, with one of those names.

## Common queries

```promql
# Collectors that are failing
scrape_collector_success == 0

# Slowest collectors
topk(5, scrape_collector_duration_seconds)
```

## Caveats

- **A failed collector may still export some of its metrics.** It stops
  at the first error, so metrics sent before the error are still there.
  The error is written to the exporter's log.
- **Success does not mean data was found.** A collector reports 1 when
  there is nothing to collect. For example, `smart` and `megaraid` report
  1 when `smartctl` or `storcli` is not installed, and `temperature`
  reports 1 on a machine without sensors.
- **Durations don't add up to the scrape time.** Collectors run in
  parallel, except `gpu`, `process` and `processio`, which run one after
  another. For the time of the whole scrape, use Prometheus's own
  `scrape_duration_seconds`.
- **Some slow work happens in the background,** so it doesn't show up here.
  SMART, MegaRAID and process memory (PSS) are refreshed by background
  loops, and the scrape only reads their last result.

## Metrics

### scrape_collector_duration_seconds

Gauge. Time the collector took during the last scrape, in seconds.

### scrape_collector_success

Gauge. 1 if the collector finished without error during the last scrape,
else 0.
