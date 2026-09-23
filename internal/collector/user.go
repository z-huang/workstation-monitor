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
		"Total instantaneous CPU usage percentage summed across all of a user's processes (since the previous scrape; 100 = one fully busy core).",
		[]string{"uid", "user"}, nil,
	)
	userMemoryUsedBytesDesc = prometheus.NewDesc(
		prometheus.BuildFQName(namespace, "user", "memory_used_bytes"),
		"Total proportional set size (PSS) summed across all of a user's processes.",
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
// Process.Percent(0) computes CPU% as a delta against the values recorded
// on its previous call (returning 0 the first time); reusing the same
// instance between scrapes is what turns that into a per-scrape
// instantaneous reading instead of a lifetime average.
var processCache = struct {
	sync.Mutex
	byPID map[int32]*process.Process
}{byPID: make(map[int32]*process.Process)}

// instantCPUMemo stores the Percent(0) reading for each pid within a single
// scrape so GPU and process/user collectors share one sample. Without it,
// the second caller would see only the tiny delta since the first call in
// the same scrape (~0%). Cleared at the start of every Collect.
var instantCPUMemo = struct {
	sync.Mutex
	byPID map[int32]float64
}{byPID: make(map[int32]float64)}

func resetInstantCPUMemo() {
	instantCPUMemo.Lock()
	instantCPUMemo.byPID = make(map[int32]float64)
	instantCPUMemo.Unlock()
}

// instantCPUPercent returns the process's CPU usage since the previous
// scrape (100 = one fully busy core; may exceed 100 on multi-threaded
// processes). Results are memoized per scrape — see instantCPUMemo.
func instantCPUPercent(p *process.Process) (float64, error) {
	instantCPUMemo.Lock()
	defer instantCPUMemo.Unlock()

	if pct, ok := instantCPUMemo.byPID[p.Pid]; ok {
		return pct, nil
	}
	pct, err := p.Percent(0)
	if err != nil {
		return 0, err
	}
	instantCPUMemo.byPID[p.Pid] = pct
	return pct, nil
}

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
// processCache entry when present so Percent(0) deltas stay consistent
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

// processMemWorkers is how many concurrent /proc reads to use when loading
// PSS/swap. smaps_rollup is expensive; parallelism keeps scrapes under
// typical Prometheus timeouts.
const processMemWorkers = 32

// collectUserProcess reports per-process and per-user CPU, PSS, swap, and
// thread metrics in a single pass. PSS/swap are read once per pid (in
// parallel) and shared by both aggregations so summing user memory does
// not double-count shared pages or double the /proc I/O cost.
func collectUserProcess(ch chan<- prometheus.Metric) error {
	live, err := liveProcesses()
	if err != nil {
		return err
	}

	pids := make([]int32, 0, len(live))
	for pid := range live {
		pids = append(pids, pid)
	}
	pss, swap := loadProcessMem(pids)

	cpuPercent := make(map[string]float64) // keyed by uid
	memUsed := make(map[string]uint64)
	swapUsed := make(map[string]uint64)
	procCount := make(map[string]float64)
	threads := make(map[string]float64)
	names := make(map[string]string) // uid -> username

	for pid, p := range live {
		name, err := p.Name()
		if err != nil {
			name = ""
		}
		uid, owner := processOwner(uint32(pid))
		pidStr := strconv.Itoa(int(pid))

		var pct float64
		if pcpu, err := instantCPUPercent(p); err == nil {
			pct = pcpu
			ch <- prometheus.MustNewConstMetric(processCPUPercentDesc, prometheus.GaugeValue, pct, pidStr, name, uid, owner)
		}
		ch <- prometheus.MustNewConstMetric(processMemoryUsedBytesDesc, prometheus.GaugeValue, float64(pss[pid]), pidStr, name, uid, owner)
		ch <- prometheus.MustNewConstMetric(processSwapUsedBytesDesc, prometheus.GaugeValue, float64(swap[pid]), pidStr, name, uid, owner)
		var nThreads float64
		if n, err := p.NumThreads(); err == nil {
			nThreads = float64(n)
			ch <- prometheus.MustNewConstMetric(processThreadsDesc, prometheus.GaugeValue, nThreads, pidStr, name, uid, owner)
		}

		if owner == "" {
			continue
		}
		names[uid] = owner
		procCount[uid]++
		cpuPercent[uid] += pct
		memUsed[uid] += pss[pid]
		swapUsed[uid] += swap[pid]
		threads[uid] += nThreads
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

// loadProcessMem returns PSS and swap maps for pids, reading /proc in
// parallel and skipping kernel threads (empty cmdline).
func loadProcessMem(pids []int32) (pss, swap map[int32]uint64) {
	pss = make(map[int32]uint64, len(pids))
	swap = make(map[int32]uint64, len(pids))
	var mu sync.Mutex
	var wg sync.WaitGroup
	sem := make(chan struct{}, processMemWorkers)

	for _, pid := range pids {
		if isKernelThread(pid) {
			continue
		}
		wg.Add(1)
		sem <- struct{}{}
		go func(pid int32) {
			defer wg.Done()
			defer func() { <-sem }()
			p := readProcessPSSBytes(pid)
			s := readProcessSwapBytes(pid)
			mu.Lock()
			pss[pid] = p
			swap[pid] = s
			mu.Unlock()
		}(pid)
	}
	wg.Wait()
	return pss, swap
}

// isKernelThread reports whether pid has an empty cmdline (kernel threads
// and some zombies). They have no useful smaps_rollup; skipping them avoids
// thousands of failing /proc opens per scrape.
func isKernelThread(pid int32) bool {
	data, err := os.ReadFile(fmt.Sprintf("/proc/%d/cmdline", pid))
	return err != nil || len(data) == 0
}

func readProcessSwapBytes(pid int32) uint64 {
	data, err := os.ReadFile(fmt.Sprintf("/proc/%d/status", pid))
	if err != nil {
		return 0
	}
	return parseProcKBField(string(data), "VmSwap:")
}

func readProcessPSSBytes(pid int32) uint64 {
	data, err := os.ReadFile(fmt.Sprintf("/proc/%d/smaps_rollup", pid))
	if err != nil {
		return 0
	}
	return parseProcKBField(string(data), "Pss:")
}

// parseProcKBField returns the first line matching prefix (e.g. "Pss:" or
// "VmSwap:") as bytes. Values in /proc are reported in kB. Returns 0 if
// the prefix is missing or the value can't be parsed. Prefix must include
// the trailing colon so "Pss:" does not match "Pss_Anon:".
func parseProcKBField(data, prefix string) uint64 {
	for line := range strings.SplitSeq(data, "\n") {
		value, ok := strings.CutPrefix(line, prefix)
		if !ok {
			continue
		}
		fields := strings.Fields(value)
		if len(fields) == 0 {
			return 0
		}
		kb, err := strconv.ParseUint(fields[0], 10, 64)
		if err != nil {
			return 0
		}
		return kb * 1024
	}
	return 0
}
