package collector

import (
	"fmt"
	"os"
	"strconv"
	"strings"
	"sync"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/shirou/gopsutil/v3/process"
)

var (
	userCPUPercentDesc = prometheus.NewDesc(
		prometheus.BuildFQName(namespace, "user", "cpu_percent"),
		"Total CPU usage percentage summed across all of a user's processes.",
		[]string{"uid", "user"}, nil,
	)
	userMemoryUsedBytesDesc = prometheus.NewDesc(
		prometheus.BuildFQName(namespace, "user", "memory_used_bytes"),
		"Total resident memory summed across all of a user's processes.",
		[]string{"uid", "user"}, nil,
	)
	userSwapUsedBytesDesc = prometheus.NewDesc(
		prometheus.BuildFQName(namespace, "user", "swap_used_bytes"),
		"Total swap memory summed across all of a user's processes.",
		[]string{"uid", "user"}, nil,
	)
	userProcessCountDesc = prometheus.NewDesc(
		prometheus.BuildFQName(namespace, "user", "process_count"),
		"Number of processes owned by a user.",
		[]string{"uid", "user"}, nil,
	)
	userThreadsDesc = prometheus.NewDesc(
		prometheus.BuildFQName(namespace, "user", "threads"),
		"Total thread count summed across all of a user's processes.",
		[]string{"uid", "user"}, nil,
	)
)

// processCache holds one *process.Process per live pid across scrapes.
// Process.CPUPercent computes a delta against the values recorded on its
// previous call, falling back to an average since process creation the
// first time it's called; reusing the same instance between scrapes is
// what turns that into a proper per-scrape instantaneous reading instead
// of a lifetime average every time.
var processCache = struct {
	sync.Mutex
	byPID map[int32]*process.Process
}{byPID: make(map[int32]*process.Process)}

// liveProcesses returns a *process.Process for every currently running
// pid, reusing cached instances from the previous scrape wherever
// possible (see processCache) and dropping entries for pids that have
// since exited.
func liveProcesses() (map[int32]*process.Process, error) {
	pids, err := process.Pids()
	if err != nil {
		return nil, fmt.Errorf("process.Pids: %w", err)
	}

	processCache.Lock()
	defer processCache.Unlock()

	live := make(map[int32]*process.Process, len(pids))
	for _, pid := range pids {
		if p, ok := processCache.byPID[pid]; ok {
			live[pid] = p
			continue
		}
		p, err := process.NewProcess(pid)
		if err != nil {
			// Process exited between listing and lookup.
			continue
		}
		live[pid] = p
	}
	processCache.byPID = live

	return live, nil
}

// cachedProcess returns a *process.Process for pid, reusing the
// processCache entry when present so CPUPercent deltas stay consistent
// across collectors (GPU, user, process) within and between scrapes.
// The second return is false if the process has already exited.
func cachedProcess(pid int32) (*process.Process, bool) {
	processCache.Lock()
	defer processCache.Unlock()

	if p, ok := processCache.byPID[pid]; ok {
		return p, true
	}
	p, err := process.NewProcess(pid)
	if err != nil {
		return nil, false
	}
	processCache.byPID[pid] = p
	return p, true
}

// collectUser reports, per local user, aggregate CPU, resident memory, swap,
// process count and thread count across all of their currently running
// processes. Processes whose owner can't be resolved (already exited, or
// owned by a uid with no local user, e.g. inside a container) are skipped.
func collectUser(ch chan<- prometheus.Metric) error {
	live, err := liveProcesses()
	if err != nil {
		return err
	}

	cpuPercent := make(map[string]float64) // keyed by uid
	memUsed := make(map[string]uint64)
	swapUsed := make(map[string]uint64)
	procCount := make(map[string]float64)
	threads := make(map[string]float64)
	names := make(map[string]string) // uid -> username
	for pid, p := range live {
		owner, err := p.Username()
		if err != nil || owner == "" {
			continue
		}
		uids, err := p.Uids()
		if err != nil || len(uids) == 0 {
			continue
		}
		uid := strconv.Itoa(int(uids[0]))
		names[uid] = owner
		procCount[uid]++

		if pct, err := p.CPUPercent(); err == nil {
			cpuPercent[uid] += pct
		}
		if mi, err := p.MemoryInfo(); err == nil && mi != nil {
			memUsed[uid] += mi.RSS
		}
		// MemoryInfo() reads /proc/<pid>/statm, which has no swap field.
		// VmSwap lives in /proc/<pid>/status (same source psutil uses).
		swapUsed[uid] += processSwapBytes(pid)
		if n, err := p.NumThreads(); err == nil {
			threads[uid] += float64(n)
		}
	}

	for uid, name := range names {
		ch <- prometheus.MustNewConstMetric(userCPUPercentDesc, prometheus.GaugeValue, cpuPercent[uid], uid, name)
		ch <- prometheus.MustNewConstMetric(userMemoryUsedBytesDesc, prometheus.GaugeValue, float64(memUsed[uid]), uid, name)
		ch <- prometheus.MustNewConstMetric(userSwapUsedBytesDesc, prometheus.GaugeValue, float64(swapUsed[uid]), uid, name)
		ch <- prometheus.MustNewConstMetric(userProcessCountDesc, prometheus.GaugeValue, procCount[uid], uid, name)
		ch <- prometheus.MustNewConstMetric(userThreadsDesc, prometheus.GaugeValue, threads[uid], uid, name)
	}

	return nil
}

// processSwapBytes returns the process's VmSwap from /proc/<pid>/status, in
// bytes. Returns 0 if the process has exited or the field can't be parsed.
func processSwapBytes(pid int32) uint64 {
	data, err := os.ReadFile(fmt.Sprintf("/proc/%d/status", pid))
	if err != nil {
		return 0
	}
	for line := range strings.SplitSeq(string(data), "\n") {
		value, ok := strings.CutPrefix(line, "VmSwap:")
		if !ok {
			continue
		}
		fields := strings.Fields(value)
		if len(fields) == 0 {
			return 0
		}
		// Value is reported in kB.
		kb, err := strconv.ParseUint(fields[0], 10, 64)
		if err != nil {
			return 0
		}
		return kb * 1024
	}
	return 0
}
