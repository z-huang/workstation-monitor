package collector

import (
	"fmt"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/shirou/gopsutil/v4/mem"
)

var (
	memTotalDesc = prometheus.NewDesc(
		prometheus.BuildFQName(namespace, "memory", "total_bytes"),
		"Total physical memory.",
		nil, nil,
	)
	memUsedDesc = prometheus.NewDesc(
		prometheus.BuildFQName(namespace, "memory", "used_bytes"),
		"Used physical memory.",
		nil, nil,
	)
	memAvailableDesc = prometheus.NewDesc(
		prometheus.BuildFQName(namespace, "memory", "available_bytes"),
		"Physical memory available for new allocations.",
		nil, nil,
	)
	memUsedPercentDesc = prometheus.NewDesc(
		prometheus.BuildFQName(namespace, "memory", "used_percent"),
		"Percentage of physical memory in use.",
		nil, nil,
	)
	swapTotalDesc = prometheus.NewDesc(
		prometheus.BuildFQName(namespace, "swap", "total_bytes"),
		"Total swap memory.",
		nil, nil,
	)
	swapUsedDesc = prometheus.NewDesc(
		prometheus.BuildFQName(namespace, "swap", "used_bytes"),
		"Used swap memory.",
		nil, nil,
	)
)

func collectMemory(ch chan<- prometheus.Metric) error {
	vm, err := mem.VirtualMemory()
	if err != nil {
		return fmt.Errorf("mem.VirtualMemory: %w", err)
	}
	ch <- prometheus.MustNewConstMetric(memTotalDesc, prometheus.GaugeValue, float64(vm.Total))
	ch <- prometheus.MustNewConstMetric(memUsedDesc, prometheus.GaugeValue, float64(vm.Used))
	ch <- prometheus.MustNewConstMetric(memAvailableDesc, prometheus.GaugeValue, float64(vm.Available))
	ch <- prometheus.MustNewConstMetric(memUsedPercentDesc, prometheus.GaugeValue, vm.UsedPercent)

	swap, err := mem.SwapMemory()
	if err != nil {
		return fmt.Errorf("mem.SwapMemory: %w", err)
	}
	ch <- prometheus.MustNewConstMetric(swapTotalDesc, prometheus.GaugeValue, float64(swap.Total))
	ch <- prometheus.MustNewConstMetric(swapUsedDesc, prometheus.GaugeValue, float64(swap.Used))

	return nil
}
