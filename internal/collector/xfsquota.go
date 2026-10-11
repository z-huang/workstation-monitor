package collector

import (
	"errors"
	"fmt"
	"strings"

	"github.com/prometheus/client_golang/prometheus"
	"golang.org/x/sys/unix"
)

var (
	xfsQuotaUsedBytesDesc = prometheus.NewDesc(
		prometheus.BuildFQName(namespace, "xfs_quota", "user_used_bytes"),
		"XFS user quota: space used, in bytes.",
		[]string{"mountpoint", "uid", "user"}, nil,
	)
	xfsQuotaSoftBytesDesc = prometheus.NewDesc(
		prometheus.BuildFQName(namespace, "xfs_quota", "user_soft_limit_bytes"),
		"XFS user quota: soft space limit, in bytes (0 means unlimited).",
		[]string{"mountpoint", "uid", "user"}, nil,
	)
	xfsQuotaHardBytesDesc = prometheus.NewDesc(
		prometheus.BuildFQName(namespace, "xfs_quota", "user_hard_limit_bytes"),
		"XFS user quota: hard space limit, in bytes (0 means unlimited).",
		[]string{"mountpoint", "uid", "user"}, nil,
	)
	xfsQuotaUsedInodesDesc = prometheus.NewDesc(
		prometheus.BuildFQName(namespace, "xfs_quota", "user_used_inodes"),
		"XFS user quota: inodes used.",
		[]string{"mountpoint", "uid", "user"}, nil,
	)
	xfsQuotaSoftInodesDesc = prometheus.NewDesc(
		prometheus.BuildFQName(namespace, "xfs_quota", "user_soft_limit_inodes"),
		"XFS user quota: soft inode limit (0 means unlimited).",
		[]string{"mountpoint", "uid", "user"}, nil,
	)
	xfsQuotaHardInodesDesc = prometheus.NewDesc(
		prometheus.BuildFQName(namespace, "xfs_quota", "user_hard_limit_inodes"),
		"XFS user quota: hard inode limit (0 means unlimited).",
		[]string{"mountpoint", "uid", "user"}, nil,
	)
)

// xfsUserQuotaSuperOpts reports whether mountinfo superblock options enable
// user quota accounting on an XFS filesystem (enforced or not).
func xfsUserQuotaSuperOpts(opts map[string]string) bool {
	if _, ok := opts["usrquota"]; ok {
		return true
	}
	if _, ok := opts["uquota"]; ok {
		return true
	}
	if _, ok := opts["uqnoenforce"]; ok {
		return true
	}
	return false
}

func collectXFSQuota(ch chan<- prometheus.Metric) error {
	mounts, err := quotaFSMounts("xfs", xfsUserQuotaSuperOpts)
	if err != nil {
		return err
	}

	var errs []string
	for _, m := range mounts {
		mp := m.MountPoint
		rows, err := readUserQuota(m)
		if err != nil {
			// XFS returns ENOSYS when quota is off entirely and ESRCH
			// when user quota accounting is off.
			if errors.Is(err, unix.ESRCH) || errors.Is(err, unix.ENOSYS) {
				continue
			}
			errs = append(errs, fmt.Sprintf("quotactl %s: %v", mp, err))
			continue
		}
		for _, r := range rows {
			name := userName(r.id)
			ch <- prometheus.MustNewConstMetric(xfsQuotaUsedBytesDesc, prometheus.GaugeValue, r.usedBytes, mp, r.id, name)
			ch <- prometheus.MustNewConstMetric(xfsQuotaSoftBytesDesc, prometheus.GaugeValue, r.softBytes, mp, r.id, name)
			ch <- prometheus.MustNewConstMetric(xfsQuotaHardBytesDesc, prometheus.GaugeValue, r.hardBytes, mp, r.id, name)
			ch <- prometheus.MustNewConstMetric(xfsQuotaUsedInodesDesc, prometheus.GaugeValue, r.usedInodes, mp, r.id, name)
			ch <- prometheus.MustNewConstMetric(xfsQuotaSoftInodesDesc, prometheus.GaugeValue, r.softInodes, mp, r.id, name)
			ch <- prometheus.MustNewConstMetric(xfsQuotaHardInodesDesc, prometheus.GaugeValue, r.hardInodes, mp, r.id, name)
		}
	}

	if len(errs) > 0 {
		return fmt.Errorf("xfs_quota: %s", strings.Join(errs, "; "))
	}
	return nil
}
