package collector

import (
	"fmt"
	"strconv"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/shirou/gopsutil/v3/process"
)

var (
	processIOReadBytesDesc = prometheus.NewDesc(
		prometheus.BuildFQName(namespace, "process", "io_read_bytes_total"),
		"Cumulative bytes a process has read from storage (excludes page-cache hits).",
		[]string{"pid", "process", "uid", "user"}, nil,
	)
	processIOWriteBytesDesc = prometheus.NewDesc(
		prometheus.BuildFQName(namespace, "process", "io_write_bytes_total"),
		"Cumulative bytes a process has written to storage.",
		[]string{"pid", "process", "uid", "user"}, nil,
	)
	processIOReadOpsDesc = prometheus.NewDesc(
		prometheus.BuildFQName(namespace, "process", "io_read_ops_total"),
		"Cumulative count of read syscalls issued by a process; rate() approximates read IOPS.",
		[]string{"pid", "process", "uid", "user"}, nil,
	)
	processIOWriteOpsDesc = prometheus.NewDesc(
		prometheus.BuildFQName(namespace, "process", "io_write_ops_total"),
		"Cumulative count of write syscalls issued by a process; rate() approximates write IOPS.",
		[]string{"pid", "process", "uid", "user"}, nil,
	)
)

// collectProcessIO reports, per process, cumulative I/O bytes and syscall
// counts read from /proc/<pid>/io. Bandwidth and IOPS are derived by taking
// rate() over these counters in Prometheus. Processes that have exited by
// the time they're inspected, or whose I/O accounting can't be read (e.g.
// no permission to read another user's /proc/<pid>/io), are skipped.
func collectProcessIO(ch chan<- prometheus.Metric) error {
	pids, err := process.Pids()
	if err != nil {
		return fmt.Errorf("process.Pids: %w", err)
	}

	for _, pid := range pids {
		p, err := process.NewProcess(pid)
		if err != nil {
			continue
		}
		io, err := p.IOCounters()
		if err != nil || io == nil {
			continue
		}
		name, err := p.Name()
		if err != nil {
			name = ""
		}
		uid, owner := processOwner(uint32(pid))
		pidStr := strconv.Itoa(int(pid))

		ch <- prometheus.MustNewConstMetric(processIOReadBytesDesc, prometheus.CounterValue, float64(io.ReadBytes), pidStr, name, uid, owner)
		ch <- prometheus.MustNewConstMetric(processIOWriteBytesDesc, prometheus.CounterValue, float64(io.WriteBytes), pidStr, name, uid, owner)
		ch <- prometheus.MustNewConstMetric(processIOReadOpsDesc, prometheus.CounterValue, float64(io.ReadCount), pidStr, name, uid, owner)
		ch <- prometheus.MustNewConstMetric(processIOWriteOpsDesc, prometheus.CounterValue, float64(io.WriteCount), pidStr, name, uid, owner)
	}

	return nil
}
