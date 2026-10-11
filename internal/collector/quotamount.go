package collector

import (
	"fmt"

	"github.com/prometheus/procfs"
)

// quotaFSMounts returns the mountinfo entries of filesystems of the given
// type for which hasUserQuota(superOpts) is true.
//
// Only whole-filesystem mounts (mountinfo Root == "/") are returned, and each
// device (major:minor) is reported once. This skips bind mounts such as
// systemd PrivateTmp's /tmp overlay, which inherit the parent FS's options in
// /proc/mounts but are not valid quotactl targets.
func quotaFSMounts(fstype string, hasUserQuota func(superOpts map[string]string) bool) ([]*procfs.MountInfo, error) {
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

func filterQuotaMountpoints(mounts []*procfs.MountInfo, fstype string, hasUserQuota func(map[string]string) bool) []*procfs.MountInfo {
	seen := make(map[string]bool)
	var out []*procfs.MountInfo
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
		out = append(out, m)
	}
	return out
}
