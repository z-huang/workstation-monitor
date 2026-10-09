# User

| Metric | Type | Description |
| --- | --- | --- |
| `user_cpu_percent{uid,user}` | gauge | Total instantaneous CPU usage summed across a user's processes since the previous scrape (100 = one fully busy core). |
| `user_memory_used_bytes{uid,user}` | gauge | Total PSS summed across a user's processes (refreshed in the background every 15s; see process_memory_used_bytes). |
| `user_swap_used_bytes{uid,user}` | gauge | Total swap memory summed across a user's processes. |
| `user_process_count{uid,user}` | gauge | Number of processes owned by a user. |
| `user_threads{uid,user}` | gauge | Total thread count summed across a user's processes. |
