package collector

import (
	"errors"
	"fmt"
	"strings"

	"github.com/prometheus/client_golang/prometheus"
	"golang.org/x/sys/unix"
)

var (
	quotaLabels = []string{"fstype", "mountpoint", "uid", "user"}

	quotaUsedBytesDesc = prometheus.NewDesc(
		prometheus.BuildFQName(namespace, "quota", "user_used_bytes"),
		"User quota: space used, in bytes.",
		quotaLabels, nil,
	)
	quotaSoftBytesDesc = prometheus.NewDesc(
		prometheus.BuildFQName(namespace, "quota", "user_soft_limit_bytes"),
		"User quota: soft space limit, in bytes (0 means unlimited).",
		quotaLabels, nil,
	)
	quotaHardBytesDesc = prometheus.NewDesc(
		prometheus.BuildFQName(namespace, "quota", "user_hard_limit_bytes"),
		"User quota: hard space limit, in bytes (0 means unlimited).",
		quotaLabels, nil,
	)
	quotaUsedInodesDesc = prometheus.NewDesc(
		prometheus.BuildFQName(namespace, "quota", "user_used_inodes"),
		"User quota: inodes used.",
		quotaLabels, nil,
	)
	quotaSoftInodesDesc = prometheus.NewDesc(
		prometheus.BuildFQName(namespace, "quota", "user_soft_limit_inodes"),
		"User quota: soft inode limit (0 means unlimited).",
		quotaLabels, nil,
	)
	quotaHardInodesDesc = prometheus.NewDesc(
		prometheus.BuildFQName(namespace, "quota", "user_hard_limit_inodes"),
		"User quota: hard inode limit (0 means unlimited).",
		quotaLabels, nil,
	)
)

// quotaFS describes how to find quota-capable mounts of one filesystem type
// and how it reports that user quota is off.
type quotaFS struct {
	fstype       string
	hasUserQuota func(superOpts map[string]string) bool
	quotaOff     func(err error) bool
}

var quotaFilesystems = []quotaFS{
	{
		// Probe every whole-filesystem ext4 mount. Feature-based / hidden
		// quotas (DQF_SYS_FILE via tune2fs -O quota + quotaon) often omit
		// usrquota/quota/usrjquota from mountinfo SuperOptions, so option
		// filtering would miss them. ESRCH means quota is not enabled.
		fstype:       "ext4",
		hasUserQuota: func(map[string]string) bool { return true },
		quotaOff:     func(err error) bool { return errors.Is(err, unix.ESRCH) },
	},
	{
		// XFS returns ENOSYS when quota is off entirely and ESRCH when
		// user quota accounting is off.
		fstype:       "xfs",
		hasUserQuota: xfsUserQuotaSuperOpts,
		quotaOff: func(err error) bool {
			return errors.Is(err, unix.ESRCH) || errors.Is(err, unix.ENOSYS)
		},
	},
}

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

func collectQuota(ch chan<- prometheus.Metric) error {
	var errs []string
	for _, fs := range quotaFilesystems {
		mounts, err := quotaFSMounts(fs.fstype, fs.hasUserQuota)
		if err != nil {
			return err
		}
		for _, m := range mounts {
			mp := m.MountPoint
			rows, err := readUserQuota(m)
			if err != nil {
				if fs.quotaOff(err) {
					continue
				}
				errs = append(errs, fmt.Sprintf("quotactl %s: %v", mp, err))
				continue
			}
			for _, r := range rows {
				name := userName(r.id)
				ch <- prometheus.MustNewConstMetric(quotaUsedBytesDesc, prometheus.GaugeValue, r.usedBytes, fs.fstype, mp, r.id, name)
				ch <- prometheus.MustNewConstMetric(quotaSoftBytesDesc, prometheus.GaugeValue, r.softBytes, fs.fstype, mp, r.id, name)
				ch <- prometheus.MustNewConstMetric(quotaHardBytesDesc, prometheus.GaugeValue, r.hardBytes, fs.fstype, mp, r.id, name)
				ch <- prometheus.MustNewConstMetric(quotaUsedInodesDesc, prometheus.GaugeValue, r.usedInodes, fs.fstype, mp, r.id, name)
				ch <- prometheus.MustNewConstMetric(quotaSoftInodesDesc, prometheus.GaugeValue, r.softInodes, fs.fstype, mp, r.id, name)
				ch <- prometheus.MustNewConstMetric(quotaHardInodesDesc, prometheus.GaugeValue, r.hardInodes, fs.fstype, mp, r.id, name)
			}
		}
	}

	if len(errs) > 0 {
		return fmt.Errorf("quota: %s", strings.Join(errs, "; "))
	}
	return nil
}
