# NFS

Host-wide NFS client stats come from `/proc/net/rpc/nfs`. Per-mount stats
come from `/proc/self/mountstats`.

| Metric | Type | Description |
| --- | --- | --- |
| `nfs_rpcs_total` / `nfs_rpc_retransmissions_total` / `nfs_rpc_authentication_refreshes_total` | counter | Host-wide NFS client RPC stats from `/proc/net/rpc/nfs`. |
| `nfs_connections_total` / `nfs_packets_total{protocol}` | counter | NFS client network stats. |
| `nfs_requests_total{proto,method}` | counter | NFS client procedure calls by NFS version (2/3/4) and method. |
| `mountstats_nfs_age_seconds_total{export,protocol,mountaddr}` | counter | Age of the NFS mount. |
| `mountstats_nfs_{read,write,direct_read,direct_write,total_read,total_write}_bytes_total{export,protocol,mountaddr}` | counter | Per-mount bytes via read()/write(), O_DIRECT, and to/from the server. |
| `mountstats_nfs_{read,write}_pages_total{export,protocol,mountaddr}` | counter | Per-mount pages read/written via mmap. |
| `mountstats_nfs_transport_*{export,protocol,mountaddr}` | counter/gauge | RPC transport stats (sends, receives, binds, connects, backlog/sending/pending queue, bad XIDs, max RPC slots, idle time), summed across `nconnect` connections. |
| `mountstats_nfs_operations_{requests,transmissions,major_timeouts,errors}_total{export,protocol,mountaddr,operation}` | counter | Per-mount, per-NFS-operation request counts (like `nfsiostat`). |
| `mountstats_nfs_operations_{sent,received}_bytes_total{...,operation}` | counter | Per-operation bytes on the wire. |
| `mountstats_nfs_operations_{queue,response,request}_time_seconds_total{...,operation}` | counter | Per-operation cumulative queue / RTT / total execute time (÷ requests = avg latency). |
| `mountstats_nfs_event_*_total{export,protocol,mountaddr}` | counter | NFS client events (revalidates, invalidates, VFS open/lookup/access/fsync, short reads/writes, ...). |
