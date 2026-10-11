package collector

import (
	"errors"
	"fmt"
	"math"
	"strconv"
	"unsafe"

	"github.com/prometheus/procfs"
	"golang.org/x/sys/unix"
)

// userQuotaRow is one user's quota entry on a filesystem.
type userQuotaRow struct {
	id                                 string
	usedBytes, softBytes, hardBytes    float64
	usedInodes, softInodes, hardInodes float64
}

// From <linux/quota.h>.
const (
	qGetNextQuota = 0x800009
	usrQuota      = 0
	// qifBlockSize is the unit of dqb_bhardlimit / dqb_bsoftlimit
	// (QIF_DQBLKSIZE); dqb_curspace is already in bytes.
	qifBlockSize = 1024
)

// ifNextDqblk mirrors struct if_nextdqblk from <linux/quota.h>.
type ifNextDqblk struct {
	BHardLimit uint64
	BSoftLimit uint64
	CurSpace   uint64
	IHardLimit uint64
	ISoftLimit uint64
	CurInodes  uint64
	BTime      uint64
	ITime      uint64
	Valid      uint32
	ID         uint32
}

// readUserQuota walks the user quotas of mount m with the generic
// Q_GETNEXTQUOTA, one syscall per user that has a quota entry. It works for
// any filesystem implementing ->get_nextdqblk (ext4, XFS).
//
// It prefers quotactl on the block device: quotactl_fd treats
// Q_GETNEXTQUOTA as a write command and calls mnt_want_write on the fd's
// mount, so it fails with EROFS when the mount is read-only in our
// namespace (e.g. systemd ProtectSystem=strict). quotactl_fd is used only
// when no matching device node is found (e.g. /dev/root in a container).
func readUserQuota(m *procfs.MountInfo) ([]userQuotaRow, error) {
	cmd := uintptr(qGetNextQuota<<8 | usrQuota)

	if dev := quotaBlockDevice(m); dev != "" {
		devp, err := unix.BytePtrFromString(dev)
		if err != nil {
			return nil, err
		}
		return scanNextQuota(func(id uint32) (ifNextDqblk, error) {
			var d ifNextDqblk
			_, _, errno := unix.Syscall6(unix.SYS_QUOTACTL, cmd, uintptr(unsafe.Pointer(devp)), uintptr(id), uintptr(unsafe.Pointer(&d)), 0, 0)
			if errno != 0 {
				return d, errno
			}
			return d, nil
		})
	}

	fd, err := unix.Open(m.MountPoint, unix.O_RDONLY|unix.O_DIRECTORY|unix.O_CLOEXEC, 0)
	if err != nil {
		return nil, err
	}
	defer unix.Close(fd)
	return scanNextQuota(func(id uint32) (ifNextDqblk, error) {
		var d ifNextDqblk
		_, _, errno := unix.Syscall6(unix.SYS_QUOTACTL_FD, uintptr(fd), cmd, uintptr(id), uintptr(unsafe.Pointer(&d)), 0, 0)
		if errno != 0 {
			return d, errno
		}
		return d, nil
	})
}

// quotaBlockDevice returns a block device node for m's filesystem, checking
// that its major:minor matches the mount, or "" if none is found.
func quotaBlockDevice(m *procfs.MountInfo) string {
	for _, p := range []string{m.Source, "/dev/block/" + m.MajorMinorVer} {
		var st unix.Stat_t
		if unix.Stat(p, &st) != nil || st.Mode&unix.S_IFMT != unix.S_IFBLK {
			continue
		}
		if fmt.Sprintf("%d:%d", unix.Major(st.Rdev), unix.Minor(st.Rdev)) == m.MajorMinorVer {
			return p
		}
	}
	return ""
}

// scanNextQuota iterates ids with getNext (a Q_GETNEXTQUOTA call) until the
// kernel reports ENOENT. Like repquota without -v, users with zero usage and
// no limits are omitted to keep cardinality down.
func scanNextQuota(getNext func(id uint32) (ifNextDqblk, error)) ([]userQuotaRow, error) {
	var rows []userQuotaRow
	for id := uint32(0); ; {
		d, err := getNext(id)
		if errors.Is(err, unix.ENOENT) {
			return rows, nil
		}
		if err != nil {
			return nil, err
		}
		if d.CurSpace != 0 || d.CurInodes != 0 || d.BSoftLimit != 0 || d.BHardLimit != 0 || d.ISoftLimit != 0 || d.IHardLimit != 0 {
			rows = append(rows, userQuotaRow{
				id:         strconv.FormatUint(uint64(d.ID), 10),
				usedBytes:  float64(d.CurSpace),
				softBytes:  float64(d.BSoftLimit * qifBlockSize),
				hardBytes:  float64(d.BHardLimit * qifBlockSize),
				usedInodes: float64(d.CurInodes),
				softInodes: float64(d.ISoftLimit),
				hardInodes: float64(d.IHardLimit),
			})
		}
		if d.ID == math.MaxUint32 {
			return rows, nil
		}
		id = d.ID + 1
	}
}
