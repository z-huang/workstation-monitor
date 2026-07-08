package collector

import (
	"fmt"

	"github.com/prometheus/client_golang/prometheus"
	psnet "github.com/shirou/gopsutil/v3/net"
)

var (
	netRecvBytesDesc = prometheus.NewDesc(
		prometheus.BuildFQName(namespace, "network", "receive_bytes_total"),
		"Cumulative bytes received per network interface.",
		[]string{"interface"}, nil,
	)
	netSentBytesDesc = prometheus.NewDesc(
		prometheus.BuildFQName(namespace, "network", "transmit_bytes_total"),
		"Cumulative bytes transmitted per network interface.",
		[]string{"interface"}, nil,
	)
	netRecvErrorsDesc = prometheus.NewDesc(
		prometheus.BuildFQName(namespace, "network", "receive_errors_total"),
		"Cumulative receive errors per network interface.",
		[]string{"interface"}, nil,
	)
	netSentErrorsDesc = prometheus.NewDesc(
		prometheus.BuildFQName(namespace, "network", "transmit_errors_total"),
		"Cumulative transmit errors per network interface.",
		[]string{"interface"}, nil,
	)
)

func collectNetwork(ch chan<- prometheus.Metric) error {
	counters, err := psnet.IOCounters(true)
	if err != nil {
		return fmt.Errorf("net.IOCounters: %w", err)
	}
	for _, c := range counters {
		if c.Name == "lo" {
			continue
		}
		ch <- prometheus.MustNewConstMetric(netRecvBytesDesc, prometheus.CounterValue, float64(c.BytesRecv), c.Name)
		ch <- prometheus.MustNewConstMetric(netSentBytesDesc, prometheus.CounterValue, float64(c.BytesSent), c.Name)
		ch <- prometheus.MustNewConstMetric(netRecvErrorsDesc, prometheus.CounterValue, float64(c.Errin), c.Name)
		ch <- prometheus.MustNewConstMetric(netSentErrorsDesc, prometheus.CounterValue, float64(c.Errout), c.Name)
	}
	return nil
}
