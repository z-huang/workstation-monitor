package collector

import (
	"bufio"
	"bytes"
	"encoding/csv"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strconv"
	"strings"

	"github.com/prometheus/client_golang/prometheus"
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

// ext4UserQuotaOpt reports whether a single /proc/mounts option enables
// user quota accounting on an ext4 filesystem.
func ext4UserQuotaOpt(opt string) bool {
	switch {
	case opt == "usrquota", opt == "quota":
		return true
	case strings.HasPrefix(opt, "usrjquota"):
		// journaled user quota, e.g. usrjquota=aquota.user
		return true
	default:
		return false
	}
}

// ext4QuotaMountpoints returns the mountpoints of ext4 filesystems that have
// user quota accounting enabled. It reads /proc/mounts directly rather than
// going through gopsutil's disk.Partitions, because gopsutil (via
// /proc/*/mountinfo) only surfaces generic VFS mount options and drops
// filesystem-specific options such as usrquota / usrjquota=.
func ext4QuotaMountpoints() ([]string, error) {
	f, err := os.Open("/proc/mounts")
	if err != nil {
		return nil, fmt.Errorf("open /proc/mounts: %w", err)
	}
	defer f.Close()

	var mountpoints []string
	scanner := bufio.NewScanner(f)
	for scanner.Scan() {
		fields := strings.Fields(scanner.Text())
		if len(fields) < 4 || fields[2] != "ext4" {
			continue
		}
		mountpoint := fields[1]
		for opt := range strings.SplitSeq(fields[3], ",") {
			if ext4UserQuotaOpt(opt) {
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

func collectExt4Quota(ch chan<- prometheus.Metric) error {
	mountpoints, err := ext4QuotaMountpoints()
	if err != nil {
		return err
	}

	var errs []string
	for _, mp := range mountpoints {
		rows, err := runExt4QuotaReport(mp)
		if err != nil {
			errs = append(errs, err.Error())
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

// ext4QuotaRow is one parsed user row from `repquota -O csv`.
type ext4QuotaRow struct {
	id                                 string
	usedBytes, softBytes, hardBytes    float64
	usedInodes, softInodes, hardInodes float64
}

// runExt4QuotaReport runs `repquota -u -n -O csv <mountpoint>` and parses
// per-user usage rows. Without -v, users with zero usage and no limits are
// omitted, keeping cardinality down (analogous to xfs_quota report -t).
// Block columns are in 1K blocks; we convert to bytes.
func runExt4QuotaReport(mountpoint string) ([]ext4QuotaRow, error) {
	cmd := exec.Command("repquota", "-u", "-n", "-O", "csv", mountpoint)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return nil, fmt.Errorf("repquota %s: %w: %s", mountpoint, err, strings.TrimSpace(stderr.String()))
	}
	if stderr.Len() > 0 {
		return nil, fmt.Errorf("repquota %s: %s", mountpoint, uniqueLines(stderr.String()))
	}
	rows, err := parseExt4QuotaCSV(&stdout)
	if err != nil {
		return nil, fmt.Errorf("repquota %s: %w", mountpoint, err)
	}
	return rows, nil
}

// parseExt4QuotaCSV parses the CSV output of `repquota -O csv`.
// Expected header:
//
//	User,BlockStatus,FileStatus,BlockUsed,BlockSoftLimit,BlockHardLimit,BlockGrace,FileUsed,FileSoftLimit,FileHardLimit,FileGrace
func parseExt4QuotaCSV(r io.Reader) ([]ext4QuotaRow, error) {
	cr := csv.NewReader(r)
	cr.FieldsPerRecord = -1
	cr.ReuseRecord = true

	header, err := cr.Read()
	if err == io.EOF {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read csv header: %w", err)
	}
	if len(header) < 11 || header[0] != "User" {
		return nil, fmt.Errorf("unexpected csv header: %q", header)
	}

	var rows []ext4QuotaRow
	for {
		rec, err := cr.Read()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("read csv row: %w", err)
		}
		if len(rec) < 11 {
			continue
		}
		blockUsed, err1 := strconv.ParseFloat(rec[3], 64)
		blockSoft, err2 := strconv.ParseFloat(rec[4], 64)
		blockHard, err3 := strconv.ParseFloat(rec[5], 64)
		fileUsed, err4 := strconv.ParseFloat(rec[7], 64)
		fileSoft, err5 := strconv.ParseFloat(rec[8], 64)
		fileHard, err6 := strconv.ParseFloat(rec[9], 64)
		if err1 != nil || err2 != nil || err3 != nil || err4 != nil || err5 != nil || err6 != nil {
			continue
		}
		rows = append(rows, ext4QuotaRow{
			id:         strings.TrimPrefix(rec[0], "#"),
			usedBytes:  blockUsed * 1024,
			softBytes:  blockSoft * 1024,
			hardBytes:  blockHard * 1024,
			usedInodes: fileUsed,
			softInodes: fileSoft,
			hardInodes: fileHard,
		})
	}
	return rows, nil
}
