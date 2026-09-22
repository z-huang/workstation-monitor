package collector

import (
	"fmt"
	"strconv"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/shirou/gopsutil/v3/cpu"
)

var (
	cpuUsageDesc = prometheus.NewDesc(
		prometheus.BuildFQName(namespace, "cpu", "usage_percent"),
		"CPU usage percentage per logical core.",
		[]string{"cpu"}, nil,
	)
	cpuCountDesc = prometheus.NewDesc(
		prometheus.BuildFQName(namespace, "cpu", "count"),
		"Number of logical CPUs.",
		nil, nil,
	)
	cpuPhysicalCoresDesc = prometheus.NewDesc(
		prometheus.BuildFQName(namespace, "cpu", "physical_cores"),
		"Number of physical CPU cores.",
		nil, nil,
	)
)

func collectCPU(ch chan<- prometheus.Metric) error {
	percents, err := cpu.Percent(0, true)
	if err != nil {
		return fmt.Errorf("cpu.Percent: %w", err)
	}
	for i, p := range percents {
		ch <- prometheus.MustNewConstMetric(cpuUsageDesc, prometheus.GaugeValue, p, strconv.Itoa(i))
	}

	count, err := cpu.Counts(true)
	if err != nil {
		return fmt.Errorf("cpu.Counts: %w", err)
	}
	ch <- prometheus.MustNewConstMetric(cpuCountDesc, prometheus.GaugeValue, float64(count))

	physical, err := cpu.Counts(false)
	if err != nil {
		return fmt.Errorf("cpu.Counts(physical): %w", err)
	}
	ch <- prometheus.MustNewConstMetric(cpuPhysicalCoresDesc, prometheus.GaugeValue, float64(physical))

	return nil
}
