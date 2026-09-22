# Temperature

| Metric | Type | Description |
| --- | --- | --- |
| `temperature_celsius{chip,sensor}` | gauge | Current hardware sensor temperature (°C). Duplicate chip names (e.g. dual-socket coretemp) get a `.N` suffix. |
| `temperature_high_celsius{chip,sensor}` | gauge | High threshold for a sensor (°C; 0 if unknown). |
| `temperature_critical_celsius{chip,sensor}` | gauge | Critical threshold for a sensor (°C; 0 if unknown). |
