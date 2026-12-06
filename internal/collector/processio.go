package collector

import (
	"fmt"
	"os"
	"strconv"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/shirou/gopsutil/v4/process"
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
	live, err := liveProcesses()
	if err != nil {
		return err
	}

	type ioSample struct {
		pid       int32
		name, uid string
		io        *process.IOCountersStat
	}
	procs := make([]*process.Process, 0, len(live))
	for _, p := range live {
		procs = append(procs, p)
	}
	samples := make([]ioSample, len(procs))
	parallelFor(len(procs), func(i int) {
		p := procs[i]
		io, err := p.IOCounters()
		if err != nil || io == nil {
			return
		}
		data, err := os.ReadFile(fmt.Sprintf("/proc/%d/status", p.Pid))
		if err != nil {
			return
		}
		name, err := p.Name()
		if err != nil {
			name = ""
		}
		samples[i] = ioSample{pid: p.Pid, name: name, uid: parseProcStatus(string(data)).uid, io: io}
	})

	names := make(map[string]string) // uid -> username
	for _, s := range samples {
		if s.io == nil {
			continue
		}
		owner, ok := names[s.uid]
		if !ok {
			owner = userName(s.uid)
			names[s.uid] = owner
		}
		pidStr := strconv.Itoa(int(s.pid))

		ch <- prometheus.MustNewConstMetric(processIOReadBytesDesc, prometheus.CounterValue, float64(s.io.ReadBytes), pidStr, s.name, s.uid, owner)
		ch <- prometheus.MustNewConstMetric(processIOWriteBytesDesc, prometheus.CounterValue, float64(s.io.WriteBytes), pidStr, s.name, s.uid, owner)
		ch <- prometheus.MustNewConstMetric(processIOReadOpsDesc, prometheus.CounterValue, float64(s.io.ReadCount), pidStr, s.name, s.uid, owner)
		ch <- prometheus.MustNewConstMetric(processIOWriteOpsDesc, prometheus.CounterValue, float64(s.io.WriteCount), pidStr, s.name, s.uid, owner)
	}

	return nil
}
