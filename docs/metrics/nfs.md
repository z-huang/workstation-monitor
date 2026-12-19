# NFS

NFS client activity, seen three ways: host-wide totals from
`/proc/net/rpc/nfs`, per-mount stats from `/proc/self/mountstats` (the same
data `nfsiostat` shows), and per-process and per-user counts from eBPF. To
find out who is loading the NAS, see
[Per-process NFS (eBPF)](#per-process-nfs-ebpf).

## Common queries

```promql
# NFS RPCs per second sent by this host
rate(nfs_rpcs_total[5m])

# Fraction of RPCs that were retransmitted (server or network trouble)
rate(nfs_rpc_retransmissions_total[5m]) / rate(nfs_rpcs_total[5m])

# Bytes/s read from and written to the server, per mount
rate(mountstats_nfs_total_read_bytes_total[5m])
rate(mountstats_nfs_total_write_bytes_total[5m])

# Average time per request, per mount and operation, in seconds
rate(mountstats_nfs_operations_request_time_seconds_total[5m])
  / rate(mountstats_nfs_operations_requests_total[5m])

# Who is hitting the NAS with metadata operations (ls, stat, small files)
topk(10, sum by (instance, user) (rate(user_nfs_ops_total[5m])))

# Who is making the NAS read the most, in bytes/s
topk(10, sum by (instance, user) (rate(user_nfs_rpc_bytes_total{op="READ"}[5m])))

# Which processes are sending the most RPCs
topk(10, sum by (instance, user, process) (rate(process_nfs_ops_total[5m])))
```

## Caveats

- **Operation names are spelled differently in each section.**
  `nfs_requests_total` uses names like `GetAttr` in its `method` label. The
  per-mount `operation` label and the eBPF `op` label use the kernel's names,
  like `GETATTR`.
- **Buffered writes show up under root.** Dirty pages are written back to the
  server by kernel threads, so most `WRITE` RPCs are counted against those
  threads with `uid="0"`, not against the process that wrote the data. To
  find who writes, use `user_nfs_write_bytes_total` or
  `process_nfs_write_bytes_total`.
- **eBPF tracing is set up once, when the exporter starts.** If the NFS
  client modules are not loaded yet at that point (no NFS mount so far),
  `nfs_process_tracing_up` stays 0 until the exporter is restarted.
- **The eBPF `process` label is not the same as in
  [process.md](process.md).** It comes from `/proc/<pid>/comm`, which the
  kernel truncates to 15 characters, while the other `process_*` metrics use
  the full name. To join the two, match on `pid`.
- **eBPF counts are not split by mount.** RPCs to all mounts and all NFS
  servers are counted together.

## Host-wide NFS

Totals for all NFS mounts on the host, from `/proc/net/rpc/nfs`. These are
absent until the kernel's NFS client is loaded.

### nfs_rpcs_total

Counter. RPCs the NFS client has sent.

### nfs_rpc_retransmissions_total

Counter. RPCs the NFS client had to send again, usually because the server
did not answer in time.

### nfs_rpc_authentication_refreshes_total

Counter. Times the NFS client refreshed its RPC credentials.

### nfs_connections_total

Counter. TCP connections the NFS client has made.

### nfs_packets_total

Counter. Network packets the NFS client has sent, by transport (extra label
`protocol`: `tcp` or `udp`).

### nfs_requests_total

Counter. NFS procedure calls, by NFS version (extra label `proto`: `2`, `3`
or `4`) and procedure (extra label `method`, such as `GetAttr`, `Lookup`,
`Read` or `Write`). Every procedure of every version is reported, including
those that are always 0.

## Per-mount NFS

Stats for each NFS mount, from `/proc/self/mountstats`. An export that is
mounted at several paths shares one set of counters in the kernel, so it is
reported once.

Every metric in this section has these labels:

| Label | Value |
| --- | --- |
| `export` | What was mounted, as `server:/path`. |
| `protocol` | Transport protocol, such as `tcp`. |
| `mountaddr` | Server address, from the mount's `addr=` option. |

The `mountstats_nfs_operations_*` metrics add an `operation` label with the
NFS operation, such as `READ`, `WRITE` or `GETATTR`. Together they give the
same numbers as `nfsiostat`.

With the `nconnect` mount option, the client opens several connections to
the server. The `mountstats_nfs_transport_*` metrics are summed over them.

### mountstats_nfs_age_seconds_total

Counter. Seconds since the export was mounted.

### mountstats_nfs_read_bytes_total

Counter. Bytes applications read with `read()`, page-cache hits included.

### mountstats_nfs_write_bytes_total

Counter. Bytes applications wrote with `write()`.

### mountstats_nfs_direct_read_bytes_total

Counter. Bytes read from files opened with `O_DIRECT`.

### mountstats_nfs_direct_write_bytes_total

Counter. Bytes written to files opened with `O_DIRECT`.

### mountstats_nfs_total_read_bytes_total

Counter. Bytes read from the server. Compare with
`mountstats_nfs_read_bytes_total` to see how much the page cache saves.

### mountstats_nfs_total_write_bytes_total

Counter. Bytes written to the server.

### mountstats_nfs_read_pages_total

Counter. Pages read, the `readpages` field of the mount's `bytes:` line.

### mountstats_nfs_write_pages_total

Counter. Pages written, the `writepages` field of the mount's `bytes:` line.

### mountstats_nfs_transport_bind_total

Counter. Times the client has had to bind to the server from scratch.

### mountstats_nfs_transport_connect_total

Counter. TCP connections the client has made to the server.

### mountstats_nfs_transport_idle_time_seconds

Gauge. Seconds since the mount last sent or received an RPC. With
`nconnect`, the smallest value over the connections.

### mountstats_nfs_transport_sends_total

Counter. RPC requests sent to the server.

### mountstats_nfs_transport_receives_total

Counter. RPC replies received from the server.

### mountstats_nfs_transport_bad_transaction_ids_total

Counter. Replies from the server with a transaction ID the client did not
know.

### mountstats_nfs_transport_backlog_queue_total

Counter. Running total of the RPC backlog queue length, added up on every
send. Divide its rate by the rate of `mountstats_nfs_transport_sends_total`
for the average.

### mountstats_nfs_transport_maximum_rpc_slots

Gauge. Most RPC requests that have been in flight at once. With `nconnect`,
the per-connection maximums are added up.

### mountstats_nfs_transport_sending_queue_total

Counter. Running total of the sending queue length, added up on every send.

### mountstats_nfs_transport_pending_queue_total

Counter. Running total of the pending queue length, added up on every send.

### mountstats_nfs_operations_requests_total

Counter. Requests made for the operation.

### mountstats_nfs_operations_transmissions_total

Counter. Times a request for the operation was sent. More than
`mountstats_nfs_operations_requests_total` means requests were retransmitted.

### mountstats_nfs_operations_major_timeouts_total

Counter. Requests for the operation that hit a major timeout.

### mountstats_nfs_operations_errors_total

Counter. Requests for the operation that finished with an error.

### mountstats_nfs_operations_sent_bytes_total

Counter. Bytes sent for the operation, RPC headers included.

### mountstats_nfs_operations_received_bytes_total

Counter. Bytes received for the operation, RPC headers included.

### mountstats_nfs_operations_queue_time_seconds_total

Counter. Total seconds requests for the operation waited in the queue before
they were sent.

### mountstats_nfs_operations_response_time_seconds_total

Counter. Total seconds from sending a request for the operation to getting
the reply. Divide its rate by the rate of
`mountstats_nfs_operations_requests_total` for the average round-trip time.

### mountstats_nfs_operations_request_time_seconds_total

Counter. Total seconds from queuing a request for the operation until it was
fully handled. Divide its rate by the rate of
`mountstats_nfs_operations_requests_total` for the average time per request.

### NFS client events

Counters. How often the NFS client did certain things on the mount. One
metric per event:

- `mountstats_nfs_event_inode_revalidate_total`: cached inode attributes
  checked against the server.
- `mountstats_nfs_event_dnode_revalidate_total`: cached directory entries
  checked against the server.
- `mountstats_nfs_event_data_invalidate_total`: an inode's cached data was
  dropped.
- `mountstats_nfs_event_attribute_invalidate_total`: an inode's cached
  attributes were dropped.
- `mountstats_nfs_event_vfs_open_total`: files or directories opened.
- `mountstats_nfs_event_vfs_lookup_total`: directory lookups.
- `mountstats_nfs_event_vfs_access_total`: permission checks.
- `mountstats_nfs_event_vfs_update_page_total`: page updates (potential
  writes).
- `mountstats_nfs_event_vfs_read_page_total`: single pages read.
- `mountstats_nfs_event_vfs_read_pages_total`: groups of pages read.
- `mountstats_nfs_event_vfs_write_page_total`: single pages written.
- `mountstats_nfs_event_vfs_write_pages_total`: groups of pages written.
- `mountstats_nfs_event_vfs_getdents_total`: directory listings read with
  `getdents()`.
- `mountstats_nfs_event_vfs_setattr_total`: attributes set on inodes.
- `mountstats_nfs_event_vfs_flush_total`: pending writes flushed to the
  server.
- `mountstats_nfs_event_vfs_fsync_total`: `fsync()` calls.
- `mountstats_nfs_event_vfs_lock_total`: file locking attempts.
- `mountstats_nfs_event_vfs_file_release_total`: files closed and released.
- `mountstats_nfs_event_truncation_total`: files truncated.
- `mountstats_nfs_event_write_extension_total`: files grown by writing past
  their end.
- `mountstats_nfs_event_silly_rename_total`: files removed while another
  process still had them open.
- `mountstats_nfs_event_short_read_total`: reads where the server returned
  less data than asked for.
- `mountstats_nfs_event_short_write_total`: writes where the server wrote
  less data than asked for.
- `mountstats_nfs_event_jukebox_delay_total`: the server answered
  `EJUKEBOX` (data is on offline storage, try again later).
- `mountstats_nfs_event_pnfs_read_total`: pNFS reads (NFS 4.1 and later).
- `mountstats_nfs_event_pnfs_write_total`: pNFS writes (NFS 4.1 and later).

## Per-process NFS (eBPF)

Which process and user is loading the NFS server. Mountstats only gives
per-mount totals, so these come from eBPF programs the exporter attaches at
start:

![How the per-process NFS eBPF tracing works](nfs-ebpf.svg)

- `fentry/rpc_run_task` (sunrpc) sees every NFS RPC as it starts, in the
  context of the task that needs it: the process doing a `stat()`, `open()`
  or a `read()` that misses the page cache (readahead included). Async work,
  such as writeback of dirty pages, runs in kernel threads and is counted
  against them (`uid="0"`).
- `fexit/nfs_file_read` and `fexit/nfs_file_write` count the bytes each
  process moves through `read()` and `write()` on NFS files.

The struct offsets the programs follow are read from the running kernel's
BTF (`/sys/kernel/btf/vmlinux`, `/sys/kernel/btf/sunrpc` and
`/sys/kernel/btf/nfs`), so no kernel headers are needed on the host.

Loading needs root (the systemd unit runs as root), a kernel with BTF, and
the NFS client modules already loaded. Otherwise `nfs_process_tracing_up`
is 0 and the other metrics in this section are absent.

The `process_nfs_*` metrics have the `pid`, `process`, `uid` and `user`
labels described in [process.md](process.md), except that `process` is the
15-character name from `/proc/<pid>/comm`. When a process exits, its series
go away and its totals are added to the `user_nfs_*` metrics at the next
scrape, so those keep counting up. The `user_nfs_*` metrics have `uid` and
`user` labels, like the rest of [user.md](user.md).

To change the BPF program, edit `internal/collector/bpf/nfsproc.bpf.c` and
run `make bpf` (needs docker). The generated `nfsproc_bpfel.go` and
`nfsproc_bpfel.o` are committed, so a normal `go build` needs no clang.

### nfs_process_tracing_up

Gauge. 1 when the eBPF programs are attached, 0 when they are not.

### process_nfs_ops_total

Counter. NFS RPCs the process started, by operation (extra label `op`, such
as `GETATTR`, `LOOKUP`, `ACCESS`, `OPEN`, `READ` or `WRITE`).

### process_nfs_rpc_bytes_total

Counter. Bytes requested by the `READ` and `WRITE` RPCs the process started,
that is, how much it made the server read or write (extra label `op`). Only
operations that carry bytes have a series.

### process_nfs_read_bytes_total

Counter. Bytes the process read with `read()` from files on NFS, page-cache
hits included.

### process_nfs_write_bytes_total

Counter. Bytes the process wrote with `write()` to files on NFS.

### user_nfs_ops_total

Counter. `process_nfs_ops_total` summed per user (extra label `op`),
including processes that have exited.

### user_nfs_rpc_bytes_total

Counter. `process_nfs_rpc_bytes_total` summed per user (extra label `op`),
including processes that have exited.

### user_nfs_read_bytes_total

Counter. `process_nfs_read_bytes_total` summed per user, including processes
that have exited.

### user_nfs_write_bytes_total

Counter. `process_nfs_write_bytes_total` summed per user, including
processes that have exited.
