# APT

Debian/Ubuntu only; hosts without `apt-get` report no metrics. Counts come
from `apt-get --just-print dist-upgrade` against the current package lists
(the exporter never runs `apt-get update`, so the numbers are as fresh as the
last `apt update` / unattended-upgrades run). Results are cached for 1
hour because the simulation takes over a second of CPU.

| Metric | Type | Description |
| --- | --- | --- |
| `apt_upgrades_pending` | gauge | Packages a dist-upgrade would install or upgrade (same count as Ubuntu's "N updates can be applied immediately"). |
| `apt_security_upgrades_pending` | gauge | Subset of those coming from a `-security` archive. |
