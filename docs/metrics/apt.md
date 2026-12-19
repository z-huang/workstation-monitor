# APT

How many package upgrades are pending, and how many of them are security
fixes. Use these to find hosts that need patching. The counts come from
`apt-get --just-print dist-upgrade`, a dry run that changes nothing.

Debian and Ubuntu only. Hosts without `apt-get` report no `apt_` metrics.
This includes the Docker image, which has no `apt-get`.

## Common queries

```promql
# Hosts with security updates pending
apt_security_upgrades_pending > 0

# How many hosts need security updates
count(apt_security_upgrades_pending > 0)

# Hosts that have had security updates pending for a whole week
min_over_time(apt_security_upgrades_pending[7d]) > 0

# Hosts where the apt check fails
scrape_collector_success{collector="apt"} == 0
```

## Caveats

- **The exporter never runs `apt-get update`.** The counts are only as fresh
  as the package lists on the host, that is, the last `apt update` or
  unattended-upgrades run. A host whose lists are never refreshed keeps
  reporting old counts and misses newer updates.
- **The result is cached until dpkg or the package lists change.** The dry
  run costs over a second of CPU, so it runs again only when the modification
  time of `/var/lib/dpkg/status` or `/var/lib/apt/lists` changes. Installing
  packages or running `apt update` updates the numbers on the next scrape.
- **Failures are retried after 5 minutes.** If `apt-get` fails, for example
  because it runs for more than 60 s, both metrics are missing and
  `scrape_collector_success{collector="apt"}` is 0 until the next try. See
  [scrape.md](scrape.md).

## Metrics

### apt_upgrades_pending

Gauge. Number of packages a `dist-upgrade` would install or upgrade, counted
from the `Inst` lines of the dry run. New packages that an upgrade pulls in,
such as a new kernel, are included.

### apt_security_upgrades_pending

Gauge. The part of `apt_upgrades_pending` that comes from a `-security`
archive. An upgrade counts as security when any archive offering the new
version has `-security` in its name, even if it is also in `-updates`.
