package collector

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/prometheus/client_golang/prometheus"
)

const (
	aptErrorRetry = 5 * time.Minute
	aptGetTimeout = 60 * time.Second
)

// aptStatePaths change whenever the simulation result can change:
// dpkg rewrites its status file on every install or removal, and
// `apt-get update` renames fresh package lists into the lists directory.
var aptStatePaths = []string{"/var/lib/dpkg/status", "/var/lib/apt/lists"}

var (
	aptUpgradesPendingDesc = prometheus.NewDesc(
		prometheus.BuildFQName(namespace, "apt", "upgrades_pending"),
		"Number of packages apt would install or upgrade on a dist-upgrade.",
		nil, nil,
	)
	aptSecurityUpgradesPendingDesc = prometheus.NewDesc(
		prometheus.BuildFQName(namespace, "apt", "security_upgrades_pending"),
		"Number of pending apt upgrades coming from a -security archive.",
		nil, nil,
	)
)

type aptUpgrades struct {
	total    int
	security int
}

type aptSnapshot struct {
	at       time.Time
	state    []time.Time
	upgrades aptUpgrades
	err      error
}

var aptCache struct {
	sync.Mutex
	snap aptSnapshot
}

// collectApt reports how many packages can be upgraded on Debian/Ubuntu
// hosts, counted from a simulated `apt-get dist-upgrade` against the
// current package lists (it does not run `apt-get update`). The
// simulation costs over a second of CPU, so its result is reused until the
// mtime of one of aptStatePaths changes; failures are retried after
// aptErrorRetry. Hosts without apt-get report no metrics.
func collectApt(ch chan<- prometheus.Metric) error {
	u, err := cachedAptUpgrades()
	if err != nil {
		if errors.Is(err, exec.ErrNotFound) {
			return nil
		}
		return err
	}
	ch <- prometheus.MustNewConstMetric(aptUpgradesPendingDesc, prometheus.GaugeValue, float64(u.total))
	ch <- prometheus.MustNewConstMetric(aptSecurityUpgradesPendingDesc, prometheus.GaugeValue, float64(u.security))
	return nil
}

func cachedAptUpgrades() (aptUpgrades, error) {
	aptCache.Lock()
	defer aptCache.Unlock()

	state := aptState()
	snap := aptCache.snap
	if !snap.at.IsZero() && slices.Equal(snap.state, state) &&
		(snap.err == nil || time.Since(snap.at) < aptErrorRetry) {
		return snap.upgrades, snap.err
	}

	u, err := queryAptUpgrades()
	aptCache.snap = aptSnapshot{at: time.Now(), state: state, upgrades: u, err: err}
	return u, err
}

// aptState returns the mtimes of aptStatePaths, with the zero time for a
// path that cannot be stat'ed.
func aptState() []time.Time {
	state := make([]time.Time, len(aptStatePaths))
	for i, p := range aptStatePaths {
		if fi, err := os.Stat(p); err == nil {
			state[i] = fi.ModTime()
		}
	}
	return state
}

func queryAptUpgrades() (aptUpgrades, error) {
	path, err := exec.LookPath("apt-get")
	if err != nil {
		return aptUpgrades{}, err
	}

	ctx, cancel := context.WithTimeout(context.Background(), aptGetTimeout)
	defer cancel()

	var stderr bytes.Buffer
	cmd := exec.CommandContext(ctx, path, "--just-print", "dist-upgrade")
	cmd.Env = append(os.Environ(), "LC_ALL=C")
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		return aptUpgrades{}, fmt.Errorf("apt-get --just-print dist-upgrade: %w: %s", err, strings.TrimSpace(stderr.String()))
	}
	return parseAptSimulation(out), nil
}

// parseAptSimulation counts the "Inst" lines of `apt-get --just-print`
// output, e.g.
//
//	Inst base-files [13ubuntu10.4] (13ubuntu10.5 Ubuntu:24.04/noble-updates [amd64])
//
// An upgrade counts as security when any origin in the trailing
// parenthesized list is a -security archive.
func parseAptSimulation(out []byte) aptUpgrades {
	var u aptUpgrades
	sc := bufio.NewScanner(bytes.NewReader(out))
	for sc.Scan() {
		line := sc.Text()
		if !strings.HasPrefix(line, "Inst ") {
			continue
		}
		u.total++
		if i := strings.LastIndex(line, "("); i >= 0 && strings.Contains(line[i:], "-security") {
			u.security++
		}
	}
	return u
}
