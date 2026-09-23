package collector

import (
	"fmt"
	"strings"

	"github.com/prometheus/procfs"
)

// quotaFSMountpoints returns mountpoints of filesystems of the given type that
// have user quota enabled in their superblock options.
//
// Only whole-filesystem mounts (mountinfo Root == "/") are returned, and each
// device (major:minor) is reported once. This skips bind mounts such as
// systemd PrivateTmp's /tmp overlay, which inherit the parent FS's quota
// options in /proc/mounts but are not valid targets for repquota / xfs_quota.
func quotaFSMountpoints(fstype string, hasUserQuota func(superOpts map[string]string) bool) ([]string, error) {
	fs, err := procfs.NewDefaultFS()
	if err != nil {
		return nil, fmt.Errorf("procfs: %w", err)
	}
	proc, err := fs.Self()
	if err != nil {
		return nil, fmt.Errorf("procfs self: %w", err)
	}
	mounts, err := proc.MountInfo()
	if err != nil {
		return nil, fmt.Errorf("read mountinfo: %w", err)
	}
	return filterQuotaMountpoints(mounts, fstype, hasUserQuota), nil
}

func filterQuotaMountpoints(mounts []*procfs.MountInfo, fstype string, hasUserQuota func(map[string]string) bool) []string {
	seen := make(map[string]bool)
	var out []string
	for _, m := range mounts {
		if m.FSType != fstype || m.Root != "/" {
			continue
		}
		if !hasUserQuota(m.SuperOptions) {
			continue
		}
		if seen[m.MajorMinorVer] {
			continue
		}
		seen[m.MajorMinorVer] = true
		out = append(out, m.MountPoint)
	}
	return out
}

// quotaNotEnabled reports whether err indicates the mount has quota options
// but accounting is not actually turned on (e.g. never quotaon'd).
func quotaNotEnabled(err error) bool {
	return err != nil && strings.Contains(err.Error(), "has no quota enabled")
}
