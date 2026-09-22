package collector

import (
	"fmt"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/procfs"
)

// Per-mount NFS client statistics from /proc/self/mountstats, modelled on
// node_exporter's mountstats collector (node_mountstats_nfs_*). This is the
// same data nfsiostat and mountstats(8) report.

var mountstatsLabels = []string{"export", "protocol", "mountaddr"}

func newMountstatsDesc(name, help string, extraLabels ...string) *prometheus.Desc {
	return prometheus.NewDesc(
		prometheus.BuildFQName(namespace, "mountstats", "nfs_"+name),
		help,
		append(append([]string{}, mountstatsLabels...), extraLabels...), nil,
	)
}

var (
	nfsAgeDesc = newMountstatsDesc("age_seconds_total", "The age of the NFS mount in seconds.")

	nfsReadBytesDesc        = newMountstatsDesc("read_bytes_total", "Number of bytes read using the read() syscall.")
	nfsWriteBytesDesc       = newMountstatsDesc("write_bytes_total", "Number of bytes written using the write() syscall.")
	nfsDirectReadBytesDesc  = newMountstatsDesc("direct_read_bytes_total", "Number of bytes read using the read() syscall in O_DIRECT mode.")
	nfsDirectWriteBytesDesc = newMountstatsDesc("direct_write_bytes_total", "Number of bytes written using the write() syscall in O_DIRECT mode.")
	nfsTotalReadBytesDesc   = newMountstatsDesc("total_read_bytes_total", "Number of bytes read from the NFS server, in total.")
	nfsTotalWriteBytesDesc  = newMountstatsDesc("total_write_bytes_total", "Number of bytes written to the NFS server, in total.")
	nfsReadPagesDesc        = newMountstatsDesc("read_pages_total", "Number of pages read directly via mmap()'d files.")
	nfsWritePagesDesc       = newMountstatsDesc("write_pages_total", "Number of pages written directly via mmap()'d files.")

	nfsTransportBindDesc         = newMountstatsDesc("transport_bind_total", "Number of times the client has had to establish a connection from scratch to the NFS server.")
	nfsTransportConnectDesc      = newMountstatsDesc("transport_connect_total", "Number of times the client has made a TCP connection to the NFS server.")
	nfsTransportIdleTimeDesc     = newMountstatsDesc("transport_idle_time_seconds", "Duration since the NFS mount last saw any RPC traffic, in seconds.")
	nfsTransportSendsDesc        = newMountstatsDesc("transport_sends_total", "Number of RPC requests for this mount sent to the NFS server.")
	nfsTransportReceivesDesc     = newMountstatsDesc("transport_receives_total", "Number of RPC responses for this mount received from the NFS server.")
	nfsTransportBadXIDsDesc      = newMountstatsDesc("transport_bad_transaction_ids_total", "Number of times the NFS server sent a response with a transaction ID unknown to this client.")
	nfsTransportBacklogDesc      = newMountstatsDesc("transport_backlog_queue_total", "Total number of items added to the RPC backlog queue.")
	nfsTransportMaxSlotsDesc     = newMountstatsDesc("transport_maximum_rpc_slots", "Maximum number of simultaneously active RPC requests ever used.")
	nfsTransportSendingQueueDesc = newMountstatsDesc("transport_sending_queue_total", "Total number of items added to the RPC transmission sending queue.")
	nfsTransportPendingQueueDesc = newMountstatsDesc("transport_pending_queue_total", "Total number of items added to the RPC transmission pending queue.")

	nfsOpRequestsDesc      = newMountstatsDesc("operations_requests_total", "Number of requests performed for a given operation.", "operation")
	nfsOpTransmissionsDesc = newMountstatsDesc("operations_transmissions_total", "Number of times an actual RPC request has been transmitted for a given operation.", "operation")
	nfsOpMajorTimeoutsDesc = newMountstatsDesc("operations_major_timeouts_total", "Number of times a request has had a major timeout for a given operation.", "operation")
	nfsOpSentBytesDesc     = newMountstatsDesc("operations_sent_bytes_total", "Number of bytes sent for a given operation, including RPC headers and payload.", "operation")
	nfsOpReceivedBytesDesc = newMountstatsDesc("operations_received_bytes_total", "Number of bytes received for a given operation, including RPC headers and payload.", "operation")
	nfsOpQueueTimeDesc     = newMountstatsDesc("operations_queue_time_seconds_total", "Duration all requests spent queued for transmission for a given operation before they were sent, in seconds.", "operation")
	nfsOpResponseTimeDesc  = newMountstatsDesc("operations_response_time_seconds_total", "Duration all requests took to get a reply back after a request for a given operation was transmitted, in seconds.", "operation")
	nfsOpRequestTimeDesc   = newMountstatsDesc("operations_request_time_seconds_total", "Duration all requests took from when a request was enqueued to when it was completely handled for a given operation, in seconds.", "operation")
	nfsOpErrorsDesc        = newMountstatsDesc("operations_errors_total", "Number of requests that completed with an error status for a given operation.", "operation")
)

// nfsEventDescs maps each NFS event counter to its metric. The event names
// match node_exporter's node_mountstats_nfs_event_*_total metrics.
var nfsEventDescs = []struct {
	desc  *prometheus.Desc
	value func(e *procfs.NFSEventsStats) uint64
}{
	{newMountstatsDesc("event_inode_revalidate_total", "Number of times cached inode attributes are re-validated from the server."), func(e *procfs.NFSEventsStats) uint64 { return e.InodeRevalidate }},
	{newMountstatsDesc("event_dnode_revalidate_total", "Number of times cached dentry nodes are re-validated from the server."), func(e *procfs.NFSEventsStats) uint64 { return e.DnodeRevalidate }},
	{newMountstatsDesc("event_data_invalidate_total", "Number of times an inode cache is cleared."), func(e *procfs.NFSEventsStats) uint64 { return e.DataInvalidate }},
	{newMountstatsDesc("event_attribute_invalidate_total", "Number of times cached inode attributes are invalidated."), func(e *procfs.NFSEventsStats) uint64 { return e.AttributeInvalidate }},
	{newMountstatsDesc("event_vfs_open_total", "Number of times files or directories have been open()'d."), func(e *procfs.NFSEventsStats) uint64 { return e.VFSOpen }},
	{newMountstatsDesc("event_vfs_lookup_total", "Number of times a directory lookup has occurred."), func(e *procfs.NFSEventsStats) uint64 { return e.VFSLookup }},
	{newMountstatsDesc("event_vfs_access_total", "Number of times permissions have been checked."), func(e *procfs.NFSEventsStats) uint64 { return e.VFSAccess }},
	{newMountstatsDesc("event_vfs_update_page_total", "Number of updates (and potential writes) to pages."), func(e *procfs.NFSEventsStats) uint64 { return e.VFSUpdatePage }},
	{newMountstatsDesc("event_vfs_read_page_total", "Number of pages read directly via mmap()'d files."), func(e *procfs.NFSEventsStats) uint64 { return e.VFSReadPage }},
	{newMountstatsDesc("event_vfs_read_pages_total", "Number of times a group of pages have been read."), func(e *procfs.NFSEventsStats) uint64 { return e.VFSReadPages }},
	{newMountstatsDesc("event_vfs_write_page_total", "Number of pages written directly via mmap()'d files."), func(e *procfs.NFSEventsStats) uint64 { return e.VFSWritePage }},
	{newMountstatsDesc("event_vfs_write_pages_total", "Number of times a group of pages have been written."), func(e *procfs.NFSEventsStats) uint64 { return e.VFSWritePages }},
	{newMountstatsDesc("event_vfs_getdents_total", "Number of times directory entries have been read with getdents()."), func(e *procfs.NFSEventsStats) uint64 { return e.VFSGetdents }},
	{newMountstatsDesc("event_vfs_setattr_total", "Number of times attributes have been set on inodes."), func(e *procfs.NFSEventsStats) uint64 { return e.VFSSetattr }},
	{newMountstatsDesc("event_vfs_flush_total", "Number of pending writes that have been forcefully flushed to the server."), func(e *procfs.NFSEventsStats) uint64 { return e.VFSFlush }},
	{newMountstatsDesc("event_vfs_fsync_total", "Number of times fsync() has been called on directories and files."), func(e *procfs.NFSEventsStats) uint64 { return e.VFSFsync }},
	{newMountstatsDesc("event_vfs_lock_total", "Number of times locking has been attempted on a file."), func(e *procfs.NFSEventsStats) uint64 { return e.VFSLock }},
	{newMountstatsDesc("event_vfs_file_release_total", "Number of times files have been closed and released."), func(e *procfs.NFSEventsStats) uint64 { return e.VFSFileRelease }},
	{newMountstatsDesc("event_truncation_total", "Number of times files have been truncated."), func(e *procfs.NFSEventsStats) uint64 { return e.Truncation }},
	{newMountstatsDesc("event_write_extension_total", "Number of times a file has been grown due to writes beyond its existing end."), func(e *procfs.NFSEventsStats) uint64 { return e.WriteExtension }},
	{newMountstatsDesc("event_silly_rename_total", "Number of times a file was removed while still open by another process."), func(e *procfs.NFSEventsStats) uint64 { return e.SillyRename }},
	{newMountstatsDesc("event_short_read_total", "Number of times the NFS server gave less data than expected while reading."), func(e *procfs.NFSEventsStats) uint64 { return e.ShortRead }},
	{newMountstatsDesc("event_short_write_total", "Number of times the NFS server wrote less data than expected while writing."), func(e *procfs.NFSEventsStats) uint64 { return e.ShortWrite }},
	{newMountstatsDesc("event_jukebox_delay_total", "Number of times the NFS server indicated EJUKEBOX; retrieving data from offline storage."), func(e *procfs.NFSEventsStats) uint64 { return e.JukeboxDelay }},
	{newMountstatsDesc("event_pnfs_read_total", "Number of NFS v4.1+ pNFS reads."), func(e *procfs.NFSEventsStats) uint64 { return e.PNFSRead }},
	{newMountstatsDesc("event_pnfs_write_total", "Number of NFS v4.1+ pNFS writes."), func(e *procfs.NFSEventsStats) uint64 { return e.PNFSWrite }},
}

// nfsDeviceIdentifier identifies an NFS superblock. The same export mounted
// at several paths (or bind-mounted) shares one set of counters, so only the
// first occurrence is reported, as in node_exporter.
type nfsDeviceIdentifier struct {
	device, protocol, mountAddress string
}

func collectMountstats(ch chan<- prometheus.Metric) error {
	fs, err := procfs.NewDefaultFS()
	if err != nil {
		return fmt.Errorf("procfs.NewDefaultFS: %w", err)
	}
	proc, err := fs.Self()
	if err != nil {
		return fmt.Errorf("procfs self: %w", err)
	}
	mounts, err := proc.MountStats()
	if err != nil {
		return fmt.Errorf("read mountstats: %w", err)
	}
	mountsInfo, err := proc.MountInfo()
	if err != nil {
		return fmt.Errorf("read mountinfo: %w", err)
	}
	// The server address is only in mountinfo's super options, not in
	// mountstats, so join the two by mountpoint.
	mountAddrs := make(map[string]string, len(mountsInfo))
	for _, mi := range mountsInfo {
		mountAddrs[mi.MountPoint] = mi.SuperOptions["addr"]
	}

	seen := make(map[nfsDeviceIdentifier]bool)
	for _, m := range mounts {
		stats, ok := m.Stats.(*procfs.MountStatsNFS)
		if !ok || len(stats.Transport) == 0 {
			continue
		}
		id := nfsDeviceIdentifier{m.Device, stats.Transport[0].Protocol, mountAddrs[m.Mount]}
		if seen[id] {
			continue
		}
		seen[id] = true
		collectNFSMountStats(ch, stats, id.device, id.protocol, id.mountAddress)
	}
	return nil
}

func collectNFSMountStats(ch chan<- prometheus.Metric, s *procfs.MountStatsNFS, export, protocol, mountAddress string) {
	labels := []string{export, protocol, mountAddress}
	counter := func(desc *prometheus.Desc, v uint64, extra ...string) {
		ch <- prometheus.MustNewConstMetric(desc, prometheus.CounterValue, float64(v), append(labels, extra...)...)
	}
	gauge := func(desc *prometheus.Desc, v uint64) {
		ch <- prometheus.MustNewConstMetric(desc, prometheus.GaugeValue, float64(v), labels...)
	}
	seconds := func(desc *prometheus.Desc, ms uint64, extra ...string) {
		ch <- prometheus.MustNewConstMetric(desc, prometheus.CounterValue, float64(ms)/1000, append(labels, extra...)...)
	}

	ch <- prometheus.MustNewConstMetric(nfsAgeDesc, prometheus.CounterValue, s.Age.Seconds(), labels...)

	counter(nfsReadBytesDesc, s.Bytes.Read)
	counter(nfsWriteBytesDesc, s.Bytes.Write)
	counter(nfsDirectReadBytesDesc, s.Bytes.DirectRead)
	counter(nfsDirectWriteBytesDesc, s.Bytes.DirectWrite)
	counter(nfsTotalReadBytesDesc, s.Bytes.ReadTotal)
	counter(nfsTotalWriteBytesDesc, s.Bytes.WriteTotal)
	counter(nfsReadPagesDesc, s.Bytes.ReadPages)
	counter(nfsWritePagesDesc, s.Bytes.WritePages)

	// With nconnect=N the kernel lists one xprt line per connection. Sum
	// them into a single per-mount series so the labels stay unique.
	var t procfs.NFSTransportStats
	t.IdleTimeSeconds = s.Transport[0].IdleTimeSeconds
	for _, x := range s.Transport {
		t.Bind += x.Bind
		t.Connect += x.Connect
		t.Sends += x.Sends
		t.Receives += x.Receives
		t.BadTransactionIDs += x.BadTransactionIDs
		t.CumulativeBacklog += x.CumulativeBacklog
		t.MaximumRPCSlotsUsed += x.MaximumRPCSlotsUsed
		t.CumulativeSendingQueue += x.CumulativeSendingQueue
		t.CumulativePendingQueue += x.CumulativePendingQueue
		t.IdleTimeSeconds = min(t.IdleTimeSeconds, x.IdleTimeSeconds)
	}
	counter(nfsTransportBindDesc, t.Bind)
	counter(nfsTransportConnectDesc, t.Connect)
	gauge(nfsTransportIdleTimeDesc, t.IdleTimeSeconds)
	counter(nfsTransportSendsDesc, t.Sends)
	counter(nfsTransportReceivesDesc, t.Receives)
	counter(nfsTransportBadXIDsDesc, t.BadTransactionIDs)
	counter(nfsTransportBacklogDesc, t.CumulativeBacklog)
	gauge(nfsTransportMaxSlotsDesc, t.MaximumRPCSlotsUsed)
	counter(nfsTransportSendingQueueDesc, t.CumulativeSendingQueue)
	counter(nfsTransportPendingQueueDesc, t.CumulativePendingQueue)

	for _, op := range s.Operations {
		counter(nfsOpRequestsDesc, op.Requests, op.Operation)
		counter(nfsOpTransmissionsDesc, op.Transmissions, op.Operation)
		counter(nfsOpMajorTimeoutsDesc, op.MajorTimeouts, op.Operation)
		counter(nfsOpSentBytesDesc, op.BytesSent, op.Operation)
		counter(nfsOpReceivedBytesDesc, op.BytesReceived, op.Operation)
		seconds(nfsOpQueueTimeDesc, op.CumulativeQueueMilliseconds, op.Operation)
		seconds(nfsOpResponseTimeDesc, op.CumulativeTotalResponseMilliseconds, op.Operation)
		seconds(nfsOpRequestTimeDesc, op.CumulativeTotalRequestMilliseconds, op.Operation)
		counter(nfsOpErrorsDesc, op.Errors, op.Operation)
	}

	for _, e := range nfsEventDescs {
		counter(e.desc, e.value(&s.Events))
	}
}
