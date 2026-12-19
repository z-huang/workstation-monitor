// Package collector implements a Prometheus collector that reports
// system metrics (CPU, memory, disk, SMART, MegaRAID, load, network, host,
// temperature) for the machine the exporter runs on.
package collector

import (
	"log/slog"
	"sync"
	"time"

	"github.com/prometheus/client_golang/prometheus"
)

const namespace = ""

// Collector implements prometheus.Collector, gathering machine metrics
// on every scrape.
type Collector struct {
	logger *slog.Logger

	// mu serializes scrapes. Sub-collectors share per-scrape and
	// cross-scrape state (instantCPUMemo, processCache), and
	// overlapping scrapes from several Prometheus servers would race on it
	// and redo the expensive /proc walks concurrently.
	mu sync.Mutex

	scrapeDuration *prometheus.Desc
	scrapeSuccess  *prometheus.Desc
}

// New returns a Collector ready to be registered with a prometheus.Registry.
// It starts the background PSS, SMART and MegaRAID refreshers and the per-user load
// sampler (see pssCache, smartCache, megaraidCache, and userLoadCache), and
// attaches the per-process NFS eBPF tracer when it can (see startNFSTracer).
func New(logger *slog.Logger) *Collector {
	go runPSSRefresher(logger)
	go runSMARTRefresher(logger)
	go runMegaRAIDRefresher(logger)
	go runUserLoadSampler(logger)
	startNFSTracer(logger)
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

// subCollectorGroups lists the sub-collectors as groups that run
// concurrently with each other; members of one group run in order. The
// gpu, process, and processio collectors share cached *process.Process
// instances (see processCache) that are not safe for concurrent use, so
// they stay in one group.
func (c *Collector) subCollectorGroups() [][]subCollector {
	return [][]subCollector{
		{{"cpu", collectCPU}},
		{{"memory", collectMemory}},
		{{"disk", collectDisk}},
		{{"smart", collectSMART}},
		{{"megaraid", collectMegaRAID}},
		{{"load", collectLoad}},
		{{"userload", collectUserLoad}},
		{{"network", collectNetwork}},
		{{"host", collectHost}},
		{{"apt", collectApt}},
		{{"temperature", collectTemperature}},
		{{"quota", collectQuota}},
		{
			{"gpu", collectGPU},
			{"process", collectUserProcess},
			{"processio", collectProcessIO},
		},
		{{"nfs", collectNFS}},
		{{"mountstats", collectMountstats}},
		{{"nfsprocess", collectNFSProcess}},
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
	c.mu.Lock()
	defer c.mu.Unlock()

	resetInstantCPUMemo()
	var wg sync.WaitGroup
	for _, group := range c.subCollectorGroups() {
		wg.Go(func() {
			for _, sc := range group {
				c.runSubCollector(sc, ch)
			}
		})
	}
	wg.Wait()
}

func (c *Collector) runSubCollector(sc subCollector, ch chan<- prometheus.Metric) {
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
