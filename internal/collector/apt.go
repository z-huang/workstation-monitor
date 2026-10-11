package collector

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"sync"
	"time"

	"github.com/prometheus/client_golang/prometheus"
)

const (
	aptCacheTTL   = time.Hour
	aptGetTimeout = 60 * time.Second
)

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
	upgrades aptUpgrades
	err      error
}

var aptCache struct {
	sync.Mutex
	snap aptSnapshot
}

// collectApt reports how many packages can be upgraded on Debian/Ubuntu
// hosts, counted from a simulated `apt-get dist-upgrade` against the
// current package lists (it does not run `apt-get update`). Results are
// cached for aptCacheTTL because the simulation costs over a second of
// CPU. Hosts without apt-get report no metrics.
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

	if time.Since(aptCache.snap.at) < aptCacheTTL && !aptCache.snap.at.IsZero() {
		return aptCache.snap.upgrades, aptCache.snap.err
	}

	u, err := queryAptUpgrades()
	aptCache.snap = aptSnapshot{at: time.Now(), upgrades: u, err: err}
	return u, err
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
