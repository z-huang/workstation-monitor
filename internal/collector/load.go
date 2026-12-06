package collector

import (
	"fmt"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/shirou/gopsutil/v4/load"
)

var (
	load1Desc  = prometheus.NewDesc(prometheus.BuildFQName(namespace, "load", "1"), "Load average over 1 minute.", nil, nil)
	load5Desc  = prometheus.NewDesc(prometheus.BuildFQName(namespace, "load", "5"), "Load average over 5 minutes.", nil, nil)
	load15Desc = prometheus.NewDesc(prometheus.BuildFQName(namespace, "load", "15"), "Load average over 15 minutes.", nil, nil)
)

func collectLoad(ch chan<- prometheus.Metric) error {
	avg, err := load.Avg()
	if err != nil {
		return fmt.Errorf("load.Avg: %w", err)
	}
	ch <- prometheus.MustNewConstMetric(load1Desc, prometheus.GaugeValue, avg.Load1)
	ch <- prometheus.MustNewConstMetric(load5Desc, prometheus.GaugeValue, avg.Load5)
	ch <- prometheus.MustNewConstMetric(load15Desc, prometheus.GaugeValue, avg.Load15)
	return nil
}
