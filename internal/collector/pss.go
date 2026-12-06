package collector

import (
	"cmp"
	"fmt"
	"log/slog"
	"os"
	"slices"
	"sync"
	"time"

	"github.com/shirou/gopsutil/v4/process"
)

// pssRefreshInterval is how often the background loop re-reads PSS. A pass
// that runs longer than this is followed immediately by the next one;
// passes never overlap.
const pssRefreshInterval = 15 * time.Second

// pssCache holds the most recent PSS reading per pid, filled by
// runPSSRefresher. Reading smaps_rollup walks each process's whole page
// table, which on hosts with many large forked processes (e.g. PyTorch
// DataLoader workers sharing tens of GB each) takes many seconds, so it is
// kept off the scrape path. Values may be up to one refresh pass old.
var pssCache = struct {
	sync.RWMutex
	byPID map[int32]uint64
}{byPID: make(map[int32]uint64)}

// cachedPSS returns the last PSS reading for pid. The second return is
// false if no pass has measured the pid yet.
func cachedPSS(pid int32) (uint64, bool) {
	pssCache.RLock()
	defer pssCache.RUnlock()
	pss, ok := pssCache.byPID[pid]
	return pss, ok
}

// runPSSRefresher refreshes pssCache forever: one pass, then wait until
// pssRefreshInterval after that pass started.
func runPSSRefresher(logger *slog.Logger) {
	for {
		start := time.Now()
		n, err := refreshPSS()
		if err != nil {
			logger.Error("pss refresh failed", "err", err)
		} else {
			logger.Debug("pss refreshed", "processes", n, "duration", time.Since(start))
		}
		time.Sleep(time.Until(start.Add(pssRefreshInterval)))
	}
}

// refreshPSS reads PSS for every user-space process and replaces pssCache,
// dropping pids that have exited. It reads the largest RSS first so the
// slowest page walk overlaps with all the small ones instead of starting
// last. Kernel threads have no smaps_rollup and are skipped. Returns the
// number of processes measured.
func refreshPSS() (int, error) {
	pids, err := process.Pids()
	if err != nil {
		return 0, fmt.Errorf("process.Pids: %w", err)
	}

	type target struct {
		pid int32
		rss uint64
	}
	targets := make([]target, 0, len(pids))
	for _, pid := range pids {
		data, err := os.ReadFile(fmt.Sprintf("/proc/%d/status", pid))
		if err != nil {
			continue
		}
		st := parseProcStatus(string(data))
		if st.kernelThread {
			continue
		}
		targets = append(targets, target{pid: pid, rss: st.rss})
	}
	slices.SortFunc(targets, func(a, b target) int {
		return cmp.Compare(b.rss, a.rss)
	})

	pss := make([]uint64, len(targets))
	ok := make([]bool, len(targets))
	parallelForN(len(targets), pssWorkers, func(i int) {
		pss[i], ok[i] = readProcessPSSBytes(targets[i].pid)
	})

	byPID := make(map[int32]uint64, len(targets))
	for i, t := range targets {
		if ok[i] {
			byPID[t.pid] = pss[i]
		}
	}
	pssCache.Lock()
	pssCache.byPID = byPID
	pssCache.Unlock()
	return len(byPID), nil
}

// readProcessPSSBytes returns the PSS of pid from smaps_rollup. The second
// return is false if the process has exited or the file can't be read.
func readProcessPSSBytes(pid int32) (uint64, bool) {
	data, err := os.ReadFile(fmt.Sprintf("/proc/%d/smaps_rollup", pid))
	if err != nil {
		return 0, false
	}
	return parseProcKBField(string(data), "Pss:"), true
}
