package collector

import (
	"cmp"
	"fmt"
	"os"
	"slices"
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

// gopsutil re-reads /proc/stat for the boot time on every Times() call
// unless told to cache it. On many-core hosts /proc/stat is large, and
// paying that per pid per scrape dominated process collection.
func init() {
	process.EnableBootTimeCache(true)
}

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
// processes). Results are memoized per scrape — see instantCPUMemo. The
// memo lock is not held across Percent so different pids can be sampled
// in parallel; callers must not sample the same pid concurrently.
func instantCPUPercent(p *process.Process) (float64, error) {
	instantCPUMemo.Lock()
	pct, ok := instantCPUMemo.byPID[p.Pid]
	instantCPUMemo.Unlock()
	if ok {
		return pct, nil
	}

	pct, err := p.Percent(0)
	if err != nil {
		return 0, err
	}
	instantCPUMemo.Lock()
	instantCPUMemo.byPID[p.Pid] = pct
	instantCPUMemo.Unlock()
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

// processWorkers is how many pids to sample concurrently for the cheap
// per-pid /proc reads (stat, status, io).
const processWorkers = 32

// pssWorkers is how many smaps_rollup page-table walks run concurrently.
// The walk is pure kernel CPU (~28ms per GB of RSS) and gets far more
// expensive when run in parallel against busy training processes:
// measured on a host with ~160GB resident, one pass cost ~5.7 CPU-seconds
// with 1-2 workers but ~26 with 32. Two workers halve wall time at almost
// no extra CPU.
const pssWorkers = 2

// parallelFor calls fn(i) for every i in [0, n) using processWorkers
// goroutines and returns once all calls have finished.
func parallelFor(n int, fn func(i int)) {
	parallelForN(n, processWorkers, fn)
}

// parallelForN is parallelFor with an explicit worker count.
func parallelForN(n, workers int, fn func(i int)) {
	var wg sync.WaitGroup
	next := make(chan int)
	for range min(workers, n) {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := range next {
				fn(i)
			}
		}()
	}
	for i := range n {
		next <- i
	}
	close(next)
	wg.Wait()
}

// processSample is everything collectUserProcess reports for one pid.
type processSample struct {
	pid     int32
	name    string
	uid     string
	pss     uint64
	swap    uint64
	threads float64
	cpu     float64
	cpuOK   bool

	rss          uint64 // only used to order PSS reads
	kernelThread bool
}

// collectUserProcess reports per-process and per-user CPU, PSS, swap, and
// thread metrics in a single pass. Each pid is sampled once (in parallel)
// and shared by both aggregations so summing user memory does not
// double-count shared pages or double the /proc I/O cost.
func collectUserProcess(ch chan<- prometheus.Metric) error {
	live, err := liveProcesses()
	if err != nil {
		return err
	}

	procs := make([]*process.Process, 0, len(live))
	for _, p := range live {
		procs = append(procs, p)
	}
	samples := make([]processSample, len(procs))
	ok := make([]bool, len(procs))
	parallelFor(len(procs), func(i int) {
		samples[i], ok[i] = sampleProcess(procs[i])
	})
	loadProcessPSS(samples, ok)

	cpuPercent := make(map[string]float64) // keyed by uid
	memUsed := make(map[string]uint64)
	swapUsed := make(map[string]uint64)
	procCount := make(map[string]float64)
	threads := make(map[string]float64)
	names := make(map[string]string) // uid -> username; "" if unknown

	for i, s := range samples {
		if !ok[i] {
			continue
		}
		owner, seen := names[s.uid]
		if !seen {
			owner = userName(s.uid)
			names[s.uid] = owner
		}
		pidStr := strconv.Itoa(int(s.pid))

		if s.cpuOK {
			ch <- prometheus.MustNewConstMetric(processCPUPercentDesc, prometheus.GaugeValue, s.cpu, pidStr, s.name, s.uid, owner)
		}
		ch <- prometheus.MustNewConstMetric(processMemoryUsedBytesDesc, prometheus.GaugeValue, float64(s.pss), pidStr, s.name, s.uid, owner)
		ch <- prometheus.MustNewConstMetric(processSwapUsedBytesDesc, prometheus.GaugeValue, float64(s.swap), pidStr, s.name, s.uid, owner)
		ch <- prometheus.MustNewConstMetric(processThreadsDesc, prometheus.GaugeValue, s.threads, pidStr, s.name, s.uid, owner)

		if owner == "" {
			continue
		}
		procCount[s.uid]++
		cpuPercent[s.uid] += s.cpu
		memUsed[s.uid] += s.pss
		swapUsed[s.uid] += s.swap
		threads[s.uid] += s.threads
	}

	for uid, name := range names {
		if name == "" {
			continue
		}
		ch <- prometheus.MustNewConstMetric(userCPUPercentDesc, prometheus.GaugeValue, cpuPercent[uid], uid, name)
		ch <- prometheus.MustNewConstMetric(userMemoryUsedBytesDesc, prometheus.GaugeValue, float64(memUsed[uid]), uid, name)
		ch <- prometheus.MustNewConstMetric(userSwapUsedBytesDesc, prometheus.GaugeValue, float64(swapUsed[uid]), uid, name)
		ch <- prometheus.MustNewConstMetric(userProcessCountDesc, prometheus.GaugeValue, procCount[uid], uid, name)
		ch <- prometheus.MustNewConstMetric(userThreadsDesc, prometheus.GaugeValue, threads[uid], uid, name)
	}

	return nil
}

// sampleProcess reads one process's cheap metrics, parsing
// /proc/<pid>/status only once for uid, RSS, swap, and thread count. PSS
// is filled in afterwards by loadProcessPSS. The second return is false if
// the process has exited.
func sampleProcess(p *process.Process) (processSample, bool) {
	data, err := os.ReadFile(fmt.Sprintf("/proc/%d/status", p.Pid))
	if err != nil {
		return processSample{}, false
	}
	st := parseProcStatus(string(data))

	s := processSample{
		pid:     p.Pid,
		uid:     st.uid,
		swap:    st.swap,
		threads: float64(st.threads),
	}
	if name, err := p.Name(); err == nil {
		s.name = name
	}
	if pct, err := instantCPUPercent(p); err == nil {
		s.cpu, s.cpuOK = pct, true
	}
	s.rss, s.kernelThread = st.rss, st.kernelThread
	return s, true
}

// loadProcessPSS fills in PSS for every sampled user-space process. Reading
// smaps_rollup walks the whole page table, so its cost grows with RSS and
// one huge process can take most of a second; reading the largest first
// lets that walk overlap with all the small ones instead of starting last
// and stretching the scrape. Kernel threads have no smaps_rollup and are
// skipped.
func loadProcessPSS(samples []processSample, ok []bool) {
	order := make([]int, 0, len(samples))
	for i, s := range samples {
		if ok[i] && !s.kernelThread {
			order = append(order, i)
		}
	}
	slices.SortFunc(order, func(a, b int) int {
		return cmp.Compare(samples[b].rss, samples[a].rss)
	})
	parallelForN(len(order), pssWorkers, func(i int) {
		s := &samples[order[i]]
		s.pss = readProcessPSSBytes(s.pid)
	})
}

// procStatus holds the fields of /proc/<pid>/status this package uses.
type procStatus struct {
	uid          string // real uid
	rss          uint64 // VmRSS, in bytes
	swap         uint64 // VmSwap, in bytes
	threads      int64
	kernelThread bool
}

// parseProcStatus extracts procStatus from /proc/<pid>/status in one pass.
// Kernel threads (and zombies) have no VmSize line.
func parseProcStatus(data string) procStatus {
	st := procStatus{kernelThread: true}
	for line := range strings.SplitSeq(data, "\n") {
		key, value, ok := strings.Cut(line, ":")
		if !ok {
			continue
		}
		fields := strings.Fields(value)
		if len(fields) == 0 {
			continue
		}
		switch key {
		case "Uid":
			st.uid = fields[0]
		case "Threads":
			st.threads, _ = strconv.ParseInt(fields[0], 10, 64)
		case "VmSize":
			st.kernelThread = false
		case "VmRSS":
			if kb, err := strconv.ParseUint(fields[0], 10, 64); err == nil {
				st.rss = kb * 1024
			}
		case "VmSwap":
			if kb, err := strconv.ParseUint(fields[0], 10, 64); err == nil {
				st.swap = kb * 1024
			}
		}
	}
	return st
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
