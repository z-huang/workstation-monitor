// Package collector implements a Prometheus collector that reports
// system metrics (CPU, memory, disk, SMART, load, network, host,
// temperature) for the machine the exporter runs on.
package collector

import (
	"log/slog"
	"time"

	"github.com/prometheus/client_golang/prometheus"
)

const namespace = ""

// Collector implements prometheus.Collector, gathering machine metrics
// on every scrape.
type Collector struct {
	logger *slog.Logger

	scrapeDuration *prometheus.Desc
	scrapeSuccess  *prometheus.Desc
}

// New returns a Collector ready to be registered with a prometheus.Registry.
func New(logger *slog.Logger) *Collector {
	return &Collector{
		logger: logger,
		scrapeDuration: prometheus.NewDesc(
			prometheus.BuildFQName(namespace, "scrape", "collector_duration_seconds"),
			"Duration of a collector scrape.",
			[]string{"collector"}, nil,
		),
		scrapeSuccess: prometheus.NewDesc(
			prometheus.BuildFQName(namespace, "scrape", "collector_success"),
			"Whether a collector succeeded (1) or failed (0).",
			[]string{"collector"}, nil,
		),
	}
}

// subCollector is one group of related metrics (cpu, memory, ...).
type subCollector struct {
	name    string
	collect func(ch chan<- prometheus.Metric) error
}

func (c *Collector) subCollectors() []subCollector {
	return []subCollector{
		{"cpu", collectCPU},
		{"memory", collectMemory},
		{"disk", collectDisk},
		{"smart", collectSMART},
		{"load", collectLoad},
		{"network", collectNetwork},
		{"host", collectHost},
		{"temperature", collectTemperature},
		{"xfsquota", collectXFSQuota},
		{"ext4quota", collectExt4Quota},
		{"gpu", collectGPU},
		{"process", collectUserProcess},
		{"processio", collectProcessIO},
		{"nfs", collectNFS},
		{"mountstats", collectMountstats},
	}
}

// Describe implements prometheus.Collector. Metrics are described
// dynamically in Collect, so only the meta-metrics are declared here.
func (c *Collector) Describe(ch chan<- *prometheus.Desc) {
	ch <- c.scrapeDuration
	ch <- c.scrapeSuccess
}

// Collect implements prometheus.Collector.
func (c *Collector) Collect(ch chan<- prometheus.Metric) {
	resetInstantCPUMemo()
	for _, sc := range c.subCollectors() {
		start := time.Now()
		err := sc.collect(ch)
		duration := time.Since(start).Seconds()

		ch <- prometheus.MustNewConstMetric(c.scrapeDuration, prometheus.GaugeValue, duration, sc.name)

		success := 1.0
		if err != nil {
			success = 0.0
			c.logger.Error("collector failed", "collector", sc.name, "err", err)
		}
		ch <- prometheus.MustNewConstMetric(c.scrapeSuccess, prometheus.GaugeValue, success, sc.name)
	}
}
