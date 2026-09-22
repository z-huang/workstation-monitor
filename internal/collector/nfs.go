package collector

import (
	"errors"
	"fmt"
	"os"
	"reflect"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/procfs"
	"github.com/prometheus/procfs/nfs"
)

// NFS client RPC statistics from /proc/net/rpc/nfs, modelled on
// node_exporter's nfs collector (node_nfs_*). These are host-wide totals
// across all NFS mounts; see mountstats.go for per-mount statistics.
var (
	nfsNetConnectionsDesc = prometheus.NewDesc(
		prometheus.BuildFQName(namespace, "nfs", "connections_total"),
		"Total number of NFS client TCP connections.",
		nil, nil,
	)
	nfsNetPacketsDesc = prometheus.NewDesc(
		prometheus.BuildFQName(namespace, "nfs", "packets_total"),
		"Total NFS client network packets sent, by protocol.",
		[]string{"protocol"}, nil,
	)
	nfsRPCsDesc = prometheus.NewDesc(
		prometheus.BuildFQName(namespace, "nfs", "rpcs_total"),
		"Total number of NFS client RPCs sent.",
		nil, nil,
	)
	nfsRPCRetransmissionsDesc = prometheus.NewDesc(
		prometheus.BuildFQName(namespace, "nfs", "rpc_retransmissions_total"),
		"Total number of NFS client RPCs retransmitted.",
		nil, nil,
	)
	nfsRPCAuthRefreshesDesc = prometheus.NewDesc(
		prometheus.BuildFQName(namespace, "nfs", "rpc_authentication_refreshes_total"),
		"Total number of NFS client RPC authentication refreshes.",
		nil, nil,
	)
	nfsRequestsDesc = prometheus.NewDesc(
		prometheus.BuildFQName(namespace, "nfs", "requests_total"),
		"Total number of NFS client procedures invoked, by NFS version and method.",
		[]string{"proto", "method"}, nil,
	)
)

func collectNFS(ch chan<- prometheus.Metric) error {
	fs, err := nfs.NewFS(procfs.DefaultMountPoint)
	if err != nil {
		return fmt.Errorf("nfs.NewFS: %w", err)
	}
	stats, err := fs.ClientRPCStats()
	if err != nil {
		// The file only exists once the nfs kernel module is loaded; a host
		// without NFS mounts is not an error.
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return fmt.Errorf("read /proc/net/rpc/nfs: %w", err)
	}

	ch <- prometheus.MustNewConstMetric(nfsNetConnectionsDesc, prometheus.CounterValue, float64(stats.Network.TCPConnect))
	ch <- prometheus.MustNewConstMetric(nfsNetPacketsDesc, prometheus.CounterValue, float64(stats.Network.UDPCount), "udp")
	ch <- prometheus.MustNewConstMetric(nfsNetPacketsDesc, prometheus.CounterValue, float64(stats.Network.TCPCount), "tcp")
	ch <- prometheus.MustNewConstMetric(nfsRPCsDesc, prometheus.CounterValue, float64(stats.ClientRPC.RPCCount))
	ch <- prometheus.MustNewConstMetric(nfsRPCRetransmissionsDesc, prometheus.CounterValue, float64(stats.ClientRPC.Retransmissions))
	ch <- prometheus.MustNewConstMetric(nfsRPCAuthRefreshesDesc, prometheus.CounterValue, float64(stats.ClientRPC.AuthRefreshes))

	collectNFSRequests(ch, "2", &stats.V2Stats)
	collectNFSRequests(ch, "3", &stats.V3Stats)
	collectNFSRequests(ch, "4", &stats.ClientV4Stats)
	return nil
}

// collectNFSRequests emits one requests_total series per procedure. The
// procfs stats structs have one uint64 field per procedure, so reflection
// maps field names to method labels (as node_exporter does).
func collectNFSRequests(ch chan<- prometheus.Metric, proto string, stats any) {
	v := reflect.ValueOf(stats).Elem()
	t := v.Type()
	for i := range v.NumField() {
		ch <- prometheus.MustNewConstMetric(nfsRequestsDesc, prometheus.CounterValue, float64(v.Field(i).Uint()), proto, t.Field(i).Name)
	}
}
