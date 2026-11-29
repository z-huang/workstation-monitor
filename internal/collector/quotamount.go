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
//
// When a device has several whole-filesystem mounts (e.g. /data1 plus the
// autofs bind of the same disk at /nfs/<host>/data1), mounts whose parent is
// an autofs mount point are passed over in favour of the real one. autofs
// mounts on demand, possibly before /data1, so neither mountinfo order nor
// mount ID reliably identifies the original. Among equally ranked mounts the
// lowest mount ID wins.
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
	fstypeByID := make(map[int]string, len(mounts))
	for _, m := range mounts {
		fstypeByID[m.MountID] = m.FSType
	}
	underAutofs := func(m *procfs.MountInfo) bool {
		return fstypeByID[m.ParentID] == "autofs"
	}
	better := func(a, b *procfs.MountInfo) bool {
		if aa, ba := underAutofs(a), underAutofs(b); aa != ba {
			return !aa
		}
		return a.MountID < b.MountID
	}

	index := make(map[string]int)
	var out []*procfs.MountInfo
	for _, m := range mounts {
		if m.FSType != fstype || m.Root != "/" {
			continue
		}
		if !hasUserQuota(m.SuperOptions) {
			continue
		}
		if i, ok := index[m.MajorMinorVer]; ok {
			if better(m, out[i]) {
				out[i] = m
			}
			continue
		}
		index[m.MajorMinorVer] = len(out)
		out = append(out, m)
	}
	return out
}
