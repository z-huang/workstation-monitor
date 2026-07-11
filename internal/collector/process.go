package collector

import (
	"strconv"

	"github.com/prometheus/client_golang/prometheus"
)

var (
	processCPUPercentDesc = prometheus.NewDesc(
		prometheus.BuildFQName(namespace, "process", "cpu_percent"),
		"CPU usage percentage of a single process.",
		[]string{"pid", "process", "uid", "user"}, nil,
	)
	processMemoryUsedBytesDesc = prometheus.NewDesc(
		prometheus.BuildFQName(namespace, "process", "memory_used_bytes"),
		"Resident memory used by a single process, in bytes.",
		[]string{"pid", "process", "uid", "user"}, nil,
	)
)

// collectProcess reports, per process, CPU usage percentage and resident
// memory. It reuses the cached *process.Process instances from
// liveProcesses so that CPUPercent reflects the delta since the previous
// scrape rather than a lifetime average. Processes that have exited, or
// whose stats can't be read (e.g. no permission), are skipped.
func collectProcess(ch chan<- prometheus.Metric) error {
	live, err := liveProcesses()
	if err != nil {
		return err
	}

	for pid, p := range live {
		name, err := p.Name()
		if err != nil {
			name = ""
		}
		uid, owner := processOwner(uint32(pid))
		pidStr := strconv.Itoa(int(pid))

		if pct, err := p.CPUPercent(); err == nil {
			ch <- prometheus.MustNewConstMetric(processCPUPercentDesc, prometheus.GaugeValue, pct, pidStr, name, uid, owner)
		}
		if mi, err := p.MemoryInfo(); err == nil && mi != nil {
			ch <- prometheus.MustNewConstMetric(processMemoryUsedBytesDesc, prometheus.GaugeValue, float64(mi.RSS), pidStr, name, uid, owner)
		}
	}

	return nil
}
