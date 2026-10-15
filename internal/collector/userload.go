package collector

import (
	"bytes"
	"fmt"
	"log/slog"
	"math"
	"os"
	"strconv"
	"sync"
	"syscall"
	"time"

	"github.com/prometheus/client_golang/prometheus"
)

var (
	userLoad1Desc = prometheus.NewDesc(
		prometheus.BuildFQName(namespace, "user", "load_1"),
		"A user's share of the 1-minute load average: exponentially averaged count of the user's threads that are runnable (R) or in uninterruptible sleep (D).",
		[]string{"uid", "user"}, nil,
	)
	userLoad5Desc = prometheus.NewDesc(
		prometheus.BuildFQName(namespace, "user", "load_5"),
		"A user's share of the 5-minute load average (see user_load_1).",
		[]string{"uid", "user"}, nil,
	)
	userLoad15Desc = prometheus.NewDesc(
		prometheus.BuildFQName(namespace, "user", "load_15"),
		"A user's share of the 15-minute load average (see user_load_1).",
		[]string{"uid", "user"}, nil,
	)
)

// userLoadInterval is how often runnable and D-state threads are counted.
// It matches the kernel's LOAD_FREQ, so with the decay factors below the
// per-user averages follow the same curve as /proc/loadavg.
const userLoadInterval = 5 * time.Second

// userLoadDecay holds exp(-interval/window) for the 1, 5, and 15 minute
// windows, the kernel's EXP_1, EXP_5, and EXP_15.
var userLoadDecay = [3]float64{
	math.Exp(-userLoadInterval.Seconds() / 60),
	math.Exp(-userLoadInterval.Seconds() / 300),
	math.Exp(-userLoadInterval.Seconds() / 900),
}

// userLoadDropBelow is the average under which an idle uid is forgotten;
// it would print as 0.00 anyway.
const userLoadDropBelow = 0.005

// userLoadCache holds the 1/5/15 minute averages per uid, updated by
// runUserLoadSampler. Like the kernel's load average they start at 0 and
// take a few windows to converge after the exporter starts.
var userLoadCache = struct {
	sync.Mutex
	byUID map[string][3]float64
}{byUID: make(map[string][3]float64)}

// runUserLoadSampler counts active threads per uid every userLoadInterval
// and folds the counts into userLoadCache.
func runUserLoadSampler(logger *slog.Logger) {
	ticker := time.NewTicker(userLoadInterval)
	defer ticker.Stop()
	for {
		start := time.Now()
		active, err := countActiveThreads()
		if err != nil {
			logger.Error("user load sample failed", "err", err)
		} else {
			updateUserLoad(active)
			logger.Debug("user load sampled", "users", len(active), "duration", time.Since(start))
		}
		<-ticker.C
	}
}

// updateUserLoad folds one sample of active-thread counts into
// userLoadCache, decaying uids that had no active threads this time.
func updateUserLoad(active map[string]int) {
	userLoadCache.Lock()
	defer userLoadCache.Unlock()

	for uid := range active {
		if _, ok := userLoadCache.byUID[uid]; !ok {
			userLoadCache.byUID[uid] = [3]float64{}
		}
	}
	for uid, avg := range userLoadCache.byUID {
		n := float64(active[uid])
		idle := n == 0
		for i, e := range userLoadDecay {
			avg[i] = avg[i]*e + n*(1-e)
			if avg[i] >= userLoadDropBelow {
				idle = false
			}
		}
		if idle {
			delete(userLoadCache.byUID, uid)
			continue
		}
		userLoadCache.byUID[uid] = avg
	}
}

// countActiveThreads returns, per real uid, how many threads are runnable
// or in uninterruptible sleep — the states the kernel counts in the load
// average. Each thread's state comes from /proc/<pid>/task/<tid>/stat;
// /proc/<pid>/status is read only for pids with at least one active
// thread, to find the owner.
func countActiveThreads() (map[string]int, error) {
	pids, err := readDirNames("/proc")
	if err != nil {
		return nil, fmt.Errorf("read /proc: %w", err)
	}

	buf := make([]byte, 1024)
	active := make(map[string]int)
	for _, pid := range pids {
		if _, err := strconv.Atoi(pid); err != nil {
			continue
		}
		taskDir := "/proc/" + pid + "/task/"
		tids, err := readDirNames(taskDir)
		if err != nil {
			continue // process exited
		}
		n := 0
		for _, tid := range tids {
			if state, ok := readTaskState(taskDir+tid+"/stat", buf); ok && (state == 'R' || state == 'D') {
				n++
			}
		}
		if n == 0 {
			continue
		}
		data, err := os.ReadFile("/proc/" + pid + "/status")
		if err != nil {
			continue
		}
		active[parseProcStatus(string(data)).uid] += n
	}
	return active, nil
}

// readDirNames lists a directory's entry names without stat-ing them.
func readDirNames(dir string) ([]string, error) {
	f, err := os.Open(dir)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return f.Readdirnames(-1)
}

// readTaskState returns the state letter from a /proc stat file, using buf
// to avoid an allocation per thread. The state follows the parenthesised
// comm, which may itself contain spaces and parentheses.
func readTaskState(path string, buf []byte) (byte, bool) {
	fd, err := syscall.Open(path, syscall.O_RDONLY|syscall.O_CLOEXEC, 0)
	if err != nil {
		return 0, false
	}
	n, err := syscall.Read(fd, buf)
	syscall.Close(fd)
	if err != nil || n <= 0 {
		return 0, false
	}
	return parseStatState(buf[:n])
}

// parseStatState extracts the state field from /proc/<pid>/stat contents.
func parseStatState(stat []byte) (byte, bool) {
	i := bytes.LastIndexByte(stat, ')')
	if i < 0 || i+2 >= len(stat) {
		return 0, false
	}
	return stat[i+2], true
}

// collectUserLoad reports the per-user load averages from userLoadCache.
// Uids with no local user are skipped, as for the other user_* metrics.
func collectUserLoad(ch chan<- prometheus.Metric) error {
	userLoadCache.Lock()
	snapshot := make(map[string][3]float64, len(userLoadCache.byUID))
	for uid, avg := range userLoadCache.byUID {
		snapshot[uid] = avg
	}
	userLoadCache.Unlock()

	for uid, avg := range snapshot {
		name := userName(uid)
		if name == "" {
			continue
		}
		ch <- prometheus.MustNewConstMetric(userLoad1Desc, prometheus.GaugeValue, avg[0], uid, name)
		ch <- prometheus.MustNewConstMetric(userLoad5Desc, prometheus.GaugeValue, avg[1], uid, name)
		ch <- prometheus.MustNewConstMetric(userLoad15Desc, prometheus.GaugeValue, avg[2], uid, name)
	}
	return nil
}
