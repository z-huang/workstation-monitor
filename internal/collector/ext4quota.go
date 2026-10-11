package collector

import (
	"errors"
	"fmt"
	"strings"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/procfs"
	"golang.org/x/sys/unix"
)

var (
	ext4QuotaUsedBytesDesc = prometheus.NewDesc(
		prometheus.BuildFQName(namespace, "ext4_quota", "user_used_bytes"),
		"ext4 user quota: space used, in bytes.",
		[]string{"mountpoint", "uid", "user"}, nil,
	)
	ext4QuotaSoftBytesDesc = prometheus.NewDesc(
		prometheus.BuildFQName(namespace, "ext4_quota", "user_soft_limit_bytes"),
		"ext4 user quota: soft space limit, in bytes (0 means unlimited).",
		[]string{"mountpoint", "uid", "user"}, nil,
	)
	ext4QuotaHardBytesDesc = prometheus.NewDesc(
		prometheus.BuildFQName(namespace, "ext4_quota", "user_hard_limit_bytes"),
		"ext4 user quota: hard space limit, in bytes (0 means unlimited).",
		[]string{"mountpoint", "uid", "user"}, nil,
	)
	ext4QuotaUsedInodesDesc = prometheus.NewDesc(
		prometheus.BuildFQName(namespace, "ext4_quota", "user_used_inodes"),
		"ext4 user quota: inodes used.",
		[]string{"mountpoint", "uid", "user"}, nil,
	)
	ext4QuotaSoftInodesDesc = prometheus.NewDesc(
		prometheus.BuildFQName(namespace, "ext4_quota", "user_soft_limit_inodes"),
		"ext4 user quota: soft inode limit (0 means unlimited).",
		[]string{"mountpoint", "uid", "user"}, nil,
	)
	ext4QuotaHardInodesDesc = prometheus.NewDesc(
		prometheus.BuildFQName(namespace, "ext4_quota", "user_hard_limit_inodes"),
		"ext4 user quota: hard inode limit (0 means unlimited).",
		[]string{"mountpoint", "uid", "user"}, nil,
	)
)

func ext4QuotaMounts() ([]*procfs.MountInfo, error) {
	// Probe every whole-filesystem ext4 mount. Feature-based / hidden
	// quotas (DQF_SYS_FILE via tune2fs -O quota + quotaon) often omit
	// usrquota/quota/usrjquota from mountinfo SuperOptions, so option
	// filtering would miss them. collectExt4Quota skips mounts where
	// quotactl reports that quota is not enabled.
	return quotaFSMounts("ext4", func(map[string]string) bool { return true })
}

func collectExt4Quota(ch chan<- prometheus.Metric) error {
	mounts, err := ext4QuotaMounts()
	if err != nil {
		return err
	}

	var errs []string
	for _, m := range mounts {
		mp := m.MountPoint
		rows, err := readUserQuota(m)
		if err != nil {
			// ESRCH: no user quota accounting on this mount (never
			// quotaon'd, or feature-based quota not turned on).
			if errors.Is(err, unix.ESRCH) {
				continue
			}
			errs = append(errs, fmt.Sprintf("quotactl %s: %v", mp, err))
			continue
		}
		for _, r := range rows {
			name := userName(r.id)
			ch <- prometheus.MustNewConstMetric(ext4QuotaUsedBytesDesc, prometheus.GaugeValue, r.usedBytes, mp, r.id, name)
			ch <- prometheus.MustNewConstMetric(ext4QuotaSoftBytesDesc, prometheus.GaugeValue, r.softBytes, mp, r.id, name)
			ch <- prometheus.MustNewConstMetric(ext4QuotaHardBytesDesc, prometheus.GaugeValue, r.hardBytes, mp, r.id, name)
			ch <- prometheus.MustNewConstMetric(ext4QuotaUsedInodesDesc, prometheus.GaugeValue, r.usedInodes, mp, r.id, name)
			ch <- prometheus.MustNewConstMetric(ext4QuotaSoftInodesDesc, prometheus.GaugeValue, r.softInodes, mp, r.id, name)
			ch <- prometheus.MustNewConstMetric(ext4QuotaHardInodesDesc, prometheus.GaugeValue, r.hardInodes, mp, r.id, name)
		}
	}

	if len(errs) > 0 {
		return fmt.Errorf("ext4_quota: %s", strings.Join(errs, "; "))
	}
	return nil
}
