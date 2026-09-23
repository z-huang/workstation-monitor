package collector

import (
	"github.com/prometheus/client_golang/prometheus"
)

var (
	processCPUPercentDesc = prometheus.NewDesc(
		prometheus.BuildFQName(namespace, "process", "cpu_percent"),
		"Instantaneous CPU usage percentage of a single process since the previous scrape (100 = one fully busy core).",
		[]string{"pid", "process", "uid", "user"}, nil,
	)
	processMemoryUsedBytesDesc = prometheus.NewDesc(
		prometheus.BuildFQName(namespace, "process", "memory_used_bytes"),
		"Proportional set size (PSS) of a single process, in bytes. Shared pages are divided among sharers so summing across processes approximates real memory use.",
		[]string{"pid", "process", "uid", "user"}, nil,
	)
	processSwapUsedBytesDesc = prometheus.NewDesc(
		prometheus.BuildFQName(namespace, "process", "swap_used_bytes"),
		"Swap memory used by a single process, in bytes.",
		[]string{"pid", "process", "uid", "user"}, nil,
	)
	processThreadsDesc = prometheus.NewDesc(
		prometheus.BuildFQName(namespace, "process", "threads"),
		"Number of threads in a single process.",
		[]string{"pid", "process", "uid", "user"}, nil,
	)
)
