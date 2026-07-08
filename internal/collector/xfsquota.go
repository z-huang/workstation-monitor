package collector

import (
	"bufio"
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"os/user"
	"strconv"
	"strings"

	"github.com/prometheus/client_golang/prometheus"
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

// quotaMountOpts are the mount options that indicate user quota accounting
// is enabled on an XFS filesystem, whether or not limits are enforced.
var quotaMountOpts = map[string]bool{
	"usrquota":    true,
	"uquota":      true,
	"uqnoenforce": true,
}

// xfsQuotaMountpoints returns the mountpoints of XFS filesystems that have
// user quota accounting enabled. It reads /proc/mounts directly rather than
// going through gopsutil's disk.Partitions, because gopsutil (via
// /proc/*/mountinfo) only surfaces generic VFS mount options (rw, relatime,
// ...) and drops filesystem-specific superblock options such as usrquota.
func xfsQuotaMountpoints() ([]string, error) {
	f, err := os.Open("/proc/mounts")
	if err != nil {
		return nil, fmt.Errorf("open /proc/mounts: %w", err)
	}
	defer f.Close()

	var mountpoints []string
	scanner := bufio.NewScanner(f)
	for scanner.Scan() {
		fields := strings.Fields(scanner.Text())
		if len(fields) < 4 || fields[2] != "xfs" {
			continue
		}
		mountpoint := fields[1]
		for opt := range strings.SplitSeq(fields[3], ",") {
			if quotaMountOpts[opt] {
				mountpoints = append(mountpoints, mountpoint)
				break
			}
		}
	}
	if err := scanner.Err(); err != nil {
		return nil, fmt.Errorf("read /proc/mounts: %w", err)
	}
	return mountpoints, nil
}

func collectXFSQuota(ch chan<- prometheus.Metric) error {
	mountpoints, err := xfsQuotaMountpoints()
	if err != nil {
		return err
	}

	var errs []string
	for _, mp := range mountpoints {
		if rows, err := runXFSQuotaReport(mp, "-b"); err != nil {
			errs = append(errs, err.Error())
		} else {
			for _, r := range rows {
				name := userName(r.id)
				ch <- prometheus.MustNewConstMetric(xfsQuotaUsedBytesDesc, prometheus.GaugeValue, r.used*1024, mp, r.id, name)
				ch <- prometheus.MustNewConstMetric(xfsQuotaSoftBytesDesc, prometheus.GaugeValue, r.soft*1024, mp, r.id, name)
				ch <- prometheus.MustNewConstMetric(xfsQuotaHardBytesDesc, prometheus.GaugeValue, r.hard*1024, mp, r.id, name)
			}
		}

		if rows, err := runXFSQuotaReport(mp, "-i"); err != nil {
			errs = append(errs, err.Error())
		} else {
			for _, r := range rows {
				name := userName(r.id)
				ch <- prometheus.MustNewConstMetric(xfsQuotaUsedInodesDesc, prometheus.GaugeValue, r.used, mp, r.id, name)
				ch <- prometheus.MustNewConstMetric(xfsQuotaSoftInodesDesc, prometheus.GaugeValue, r.soft, mp, r.id, name)
				ch <- prometheus.MustNewConstMetric(xfsQuotaHardInodesDesc, prometheus.GaugeValue, r.hard, mp, r.id, name)
			}
		}
	}

	if len(errs) > 0 {
		return fmt.Errorf("xfs_quota: %s", strings.Join(errs, "; "))
	}
	return nil
}

// quotaRow is one parsed line of `xfs_quota -x -c report` output: an
// identifier plus used/soft/hard values (blocks or inodes, depending on
// which report was requested).
type quotaRow struct {
	id               string
	used, soft, hard float64
}

// runXFSQuotaReport runs `xfs_quota -x -c "report -u -n -N -t <unit>" <mountpoint>`
// and parses the per-user usage rows. unit is "-b" for blocks or "-i" for
// inodes. -t hides all-zero rows to keep cardinality down to users who
// actually have data or a limit set on the filesystem.
func runXFSQuotaReport(mountpoint, unit string) ([]quotaRow, error) {
	cmd := exec.Command("xfs_quota", "-x", "-c", "report -u -n -N -t "+unit, mountpoint)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return nil, fmt.Errorf("xfs_quota report %s %s: %w: %s", unit, mountpoint, err, strings.TrimSpace(stderr.String()))
	}
	// xfs_quota exits 0 even when it fails to read quotas (e.g. missing
	// CAP_SYS_ADMIN), reporting the failure per-id on stderr instead. Treat
	// that as an error so a permissions problem surfaces as a failed scrape
	// rather than silently exporting no metrics.
	if stderr.Len() > 0 {
		return nil, fmt.Errorf("xfs_quota report %s %s: %s", unit, mountpoint, uniqueLines(stderr.String()))
	}

	var rows []quotaRow
	scanner := bufio.NewScanner(&stdout)
	for scanner.Scan() {
		fields := strings.Fields(scanner.Text())
		if len(fields) < 4 {
			continue
		}
		used, err1 := strconv.ParseFloat(fields[1], 64)
		soft, err2 := strconv.ParseFloat(fields[2], 64)
		hard, err3 := strconv.ParseFloat(fields[3], 64)
		if err1 != nil || err2 != nil || err3 != nil {
			continue
		}
		rows = append(rows, quotaRow{
			id:   strings.TrimPrefix(fields[0], "#"),
			used: used, soft: soft, hard: hard,
		})
	}
	return rows, scanner.Err()
}

// userName resolves a numeric uid to a username, best-effort. It returns an
// empty string if the uid has no corresponding local user.
func userName(uid string) string {
	u, err := user.LookupId(uid)
	if err != nil {
		return ""
	}
	return u.Username
}

// uniqueLines collapses repeated lines (e.g. xfs_quota prints one
// "Operation not permitted" per id it fails to query) into a short,
// de-duplicated summary suitable for an error message.
func uniqueLines(s string) string {
	seen := make(map[string]bool)
	var lines []string
	for line := range strings.SplitSeq(strings.TrimSpace(s), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || seen[line] {
			continue
		}
		seen[line] = true
		lines = append(lines, line)
	}
	return strings.Join(lines, "; ")
}
