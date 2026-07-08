package collector

import (
	"fmt"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/shirou/gopsutil/v3/host"
)

var (
	hostUptimeDesc = prometheus.NewDesc(
		prometheus.BuildFQName(namespace, "host", "uptime_seconds"),
		"Time since the host booted, in seconds.",
		nil, nil,
	)
	hostInfoDesc = prometheus.NewDesc(
		prometheus.BuildFQName(namespace, "host", "info"),
		"Host information, value is always 1.",
		[]string{"hostname", "os", "platform", "platform_version", "kernel_version"}, nil,
	)
)

func collectHost(ch chan<- prometheus.Metric) error {
	info, err := host.Info()
	if err != nil {
		return fmt.Errorf("host.Info: %w", err)
	}

	ch <- prometheus.MustNewConstMetric(hostUptimeDesc, prometheus.GaugeValue, float64(info.Uptime))
	ch <- prometheus.MustNewConstMetric(
		hostInfoDesc, prometheus.GaugeValue, 1,
		info.Hostname, info.OS, info.Platform, info.PlatformVersion, info.KernelVersion,
	)

	return nil
}
