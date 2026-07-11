package collector

import (
	"fmt"
	"strconv"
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

// collectUser reports, per local user, the aggregate CPU and resident
// memory used by all of their currently running processes. Processes whose
// owner can't be resolved (already exited, or owned by a uid with no local
// user, e.g. inside a container) are skipped.
func collectUser(ch chan<- prometheus.Metric) error {
	live, err := liveProcesses()
	if err != nil {
		return err
	}

	cpuPercent := make(map[string]float64) // keyed by uid
	memUsed := make(map[string]uint64)     // keyed by uid
	names := make(map[string]string)       // uid -> username
	for _, p := range live {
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

		if pct, err := p.CPUPercent(); err == nil {
			cpuPercent[uid] += pct
		}
		if mi, err := p.MemoryInfo(); err == nil && mi != nil {
			memUsed[uid] += mi.RSS
		}
	}

	for uid, pct := range cpuPercent {
		ch <- prometheus.MustNewConstMetric(userCPUPercentDesc, prometheus.GaugeValue, pct, uid, names[uid])
	}
	for uid, used := range memUsed {
		ch <- prometheus.MustNewConstMetric(userMemoryUsedBytesDesc, prometheus.GaugeValue, float64(used), uid, names[uid])
	}

	return nil
}
