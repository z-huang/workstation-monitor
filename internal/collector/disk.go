package collector

import (
	"fmt"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/shirou/gopsutil/v3/disk"
)

var (
	diskTotalDesc = prometheus.NewDesc(
		prometheus.BuildFQName(namespace, "disk", "total_bytes"),
		"Total disk space by mountpoint.",
		[]string{"mountpoint", "fstype"}, nil,
	)
	diskUsedDesc = prometheus.NewDesc(
		prometheus.BuildFQName(namespace, "disk", "used_bytes"),
		"Used disk space by mountpoint.",
		[]string{"mountpoint", "fstype"}, nil,
	)
	diskUsedPercentDesc = prometheus.NewDesc(
		prometheus.BuildFQName(namespace, "disk", "used_percent"),
		"Percentage of disk space used by mountpoint.",
		[]string{"mountpoint", "fstype"}, nil,
	)
	diskReadBytesDesc = prometheus.NewDesc(
		prometheus.BuildFQName(namespace, "disk", "read_bytes_total"),
		"Cumulative bytes read per disk device.",
		[]string{"device"}, nil,
	)
	diskWriteBytesDesc = prometheus.NewDesc(
		prometheus.BuildFQName(namespace, "disk", "written_bytes_total"),
		"Cumulative bytes written per disk device.",
		[]string{"device"}, nil,
	)
)

// realDevices is the set of filesystem types considered real, physical
// or network mounts. Pseudo filesystems (proc, sysfs, tmpfs, ...) are
// skipped to keep cardinality low and metrics meaningful.
var realFSTypes = map[string]bool{
	"ext4": true, "ext3": true, "ext2": true, "xfs": true, "btrfs": true,
	"zfs": true, "vfat": true, "exfat": true, "ntfs": true, "nfs": true,
	"nfs4": true, "cifs": true, "overlay": true, "apfs": true, "hfs": true,
}

func collectDisk(ch chan<- prometheus.Metric) error {
	partitions, err := disk.Partitions(false)
	if err != nil {
		return fmt.Errorf("disk.Partitions: %w", err)
	}

	for _, p := range partitions {
		if !realFSTypes[p.Fstype] {
			continue
		}
		usage, err := disk.Usage(p.Mountpoint)
		if err != nil {
			continue
		}
		ch <- prometheus.MustNewConstMetric(diskTotalDesc, prometheus.GaugeValue, float64(usage.Total), p.Mountpoint, p.Fstype)
		ch <- prometheus.MustNewConstMetric(diskUsedDesc, prometheus.GaugeValue, float64(usage.Used), p.Mountpoint, p.Fstype)
		ch <- prometheus.MustNewConstMetric(diskUsedPercentDesc, prometheus.GaugeValue, usage.UsedPercent, p.Mountpoint, p.Fstype)
	}

	ioCounters, err := disk.IOCounters()
	if err != nil {
		return fmt.Errorf("disk.IOCounters: %w", err)
	}
	for device, io := range ioCounters {
		ch <- prometheus.MustNewConstMetric(diskReadBytesDesc, prometheus.CounterValue, float64(io.ReadBytes), device)
		ch <- prometheus.MustNewConstMetric(diskWriteBytesDesc, prometheus.CounterValue, float64(io.WriteBytes), device)
	}

	return nil
}
