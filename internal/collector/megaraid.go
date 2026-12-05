package collector

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os/exec"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/prometheus/client_golang/prometheus"
)

const (
	megaraidRefreshInterval = time.Minute
	storcliTimeout          = 30 * time.Second
)

// storcliNames are tried in order; the package installs storcli64 under
// /opt/MegaRAID and leaves putting it on PATH to the admin.
var storcliNames = []string{"storcli", "storcli64", "/opt/MegaRAID/storcli/storcli64"}

var (
	megaraidControllerInfoDesc = prometheus.NewDesc(
		prometheus.BuildFQName(namespace, "megaraid", "controller_info"),
		"MegaRAID controller identity; value is always 1.",
		[]string{"controller", "model", "serial", "firmware"}, nil,
	)
	megaraidVDInfoDesc = prometheus.NewDesc(
		prometheus.BuildFQName(namespace, "megaraid", "virtual_drive_info"),
		"MegaRAID virtual drive (RAID array) and its state as storcli reports it; value is always 1.",
		[]string{"controller", "vd", "drive_group", "raid_level", "state", "name"}, nil,
	)
	megaraidVDOptimalDesc = prometheus.NewDesc(
		prometheus.BuildFQName(namespace, "megaraid", "virtual_drive_optimal"),
		"Whether the virtual drive is optimal (1) or degraded, rebuilding, offline etc. (0).",
		[]string{"controller", "vd"}, nil,
	)
	megaraidVDSizeDesc = prometheus.NewDesc(
		prometheus.BuildFQName(namespace, "megaraid", "virtual_drive_size_bytes"),
		"Usable size of the virtual drive in bytes.",
		[]string{"controller", "vd"}, nil,
	)
	megaraidPDInfoDesc = prometheus.NewDesc(
		prometheus.BuildFQName(namespace, "megaraid", "physical_drive_info"),
		"Disk attached to a MegaRAID controller and its state as storcli reports it; value is always 1.",
		[]string{"controller", "drive", "drive_group", "state", "model", "serial", "media", "interface"}, nil,
	)
	megaraidPDHealthyDesc = prometheus.NewDesc(
		prometheus.BuildFQName(namespace, "megaraid", "physical_drive_healthy"),
		"Whether the disk is in a good state (1: online, hot spare, unconfigured good, JBOD) or not (0: failed, offline, rebuilding, unconfigured bad, missing, ...).",
		[]string{"controller", "drive"}, nil,
	)
	megaraidPDSizeDesc = prometheus.NewDesc(
		prometheus.BuildFQName(namespace, "megaraid", "physical_drive_size_bytes"),
		"Size of the disk in bytes, as the controller uses it.",
		[]string{"controller", "drive"}, nil,
	)
	megaraidPDRebuildDesc = prometheus.NewDesc(
		prometheus.BuildFQName(namespace, "megaraid", "physical_drive_rebuild_progress_percent"),
		"Rebuild progress of the disk in percent; exported only while a rebuild is running.",
		[]string{"controller", "drive"}, nil,
	)
)

// megaraidPDCounters are the per-disk gauges read from storcli's detailed
// drive information, exported only for disks that report them.
var megaraidPDCounters = []struct {
	name string
	help string
}{
	{"temperature_celsius", "Disk temperature reported to the controller, in Celsius."},
	{"media_errors", "Media errors the controller has counted on the disk."},
	{"other_errors", "Other (non-media) errors the controller has counted on the disk, often link or cable problems."},
	{"predictive_failures", "Predictive failure events the controller has counted on the disk."},
	{"smart_alert", "Whether the disk has flagged a S.M.A.R.T. alert (1) or not (0)."},
}

var megaraidPDCounterDescs = func() map[string]*prometheus.Desc {
	m := make(map[string]*prometheus.Desc, len(megaraidPDCounters))
	for _, c := range megaraidPDCounters {
		m[c.name] = prometheus.NewDesc(
			prometheus.BuildFQName(namespace, "megaraid", "physical_drive_"+c.name),
			c.help, []string{"controller", "drive"}, nil,
		)
	}
	return m
}()

// megaraidHealthyPDStates are the storcli drive states that need no attention.
var megaraidHealthyPDStates = map[string]bool{
	"Onln":  true, // online, part of an array
	"GHS":   true, // global hot spare
	"DHS":   true, // dedicated hot spare
	"UGood": true, // unconfigured good
	"JBOD":  true,
}

type megaraidController struct {
	id       string
	model    string
	serial   string
	firmware string
	vds      []megaraidVD
	pds      []megaraidPD
}

type megaraidVD struct {
	vd         string
	driveGroup string
	raidLevel  string
	state      string
	name       string
	sizeBytes  *float64
}

type megaraidPD struct {
	drive      string // "<enclosure>:<slot>", as storcli prints it
	driveGroup string
	state      string
	model      string
	serial     string
	media      string
	intf       string
	sizeBytes  *float64
	rebuild    *float64
	counters   map[string]float64
}

type megaraidSnapshot struct {
	controllers []megaraidController
	err         error
}

// megaraidCache holds the most recent storcli pass, filled by
// runMegaRAIDRefresher, so storcli never runs on the scrape path.
var megaraidCache struct {
	sync.RWMutex
	snap megaraidSnapshot
}

func runMegaRAIDRefresher(logger *slog.Logger) {
	for {
		start := time.Now()
		controllers, err := queryMegaRAID()
		megaraidCache.Lock()
		megaraidCache.snap = megaraidSnapshot{controllers: controllers, err: err}
		megaraidCache.Unlock()
		if err != nil && !errors.Is(err, exec.ErrNotFound) {
			logger.Error("megaraid refresh failed", "err", err)
		} else {
			logger.Debug("megaraid refreshed", "controllers", len(controllers), "duration", time.Since(start))
		}
		time.Sleep(time.Until(start.Add(megaraidRefreshInterval)))
	}
}

// collectMegaRAID reports MegaRAID controller, array and disk state from the
// last storcli pass. Hosts without storcli export nothing.
func collectMegaRAID(ch chan<- prometheus.Metric) error {
	megaraidCache.RLock()
	snap := megaraidCache.snap
	megaraidCache.RUnlock()

	if snap.err != nil {
		if errors.Is(snap.err, exec.ErrNotFound) {
			return nil
		}
		return snap.err
	}
	for _, c := range snap.controllers {
		emitMegaRAIDController(ch, c)
	}
	return nil
}

func emitMegaRAIDController(ch chan<- prometheus.Metric, c megaraidController) {
	ch <- prometheus.MustNewConstMetric(megaraidControllerInfoDesc, prometheus.GaugeValue, 1,
		c.id, c.model, c.serial, c.firmware)
	for _, v := range c.vds {
		ch <- prometheus.MustNewConstMetric(megaraidVDInfoDesc, prometheus.GaugeValue, 1,
			c.id, v.vd, v.driveGroup, v.raidLevel, v.state, v.name)
		ch <- prometheus.MustNewConstMetric(megaraidVDOptimalDesc, prometheus.GaugeValue,
			boolToFloat(v.state == "Optl"), c.id, v.vd)
		if v.sizeBytes != nil {
			ch <- prometheus.MustNewConstMetric(megaraidVDSizeDesc, prometheus.GaugeValue, *v.sizeBytes, c.id, v.vd)
		}
	}
	for _, p := range c.pds {
		ch <- prometheus.MustNewConstMetric(megaraidPDInfoDesc, prometheus.GaugeValue, 1,
			c.id, p.drive, p.driveGroup, p.state, p.model, p.serial, p.media, p.intf)
		ch <- prometheus.MustNewConstMetric(megaraidPDHealthyDesc, prometheus.GaugeValue,
			boolToFloat(megaraidHealthyPDStates[p.state]), c.id, p.drive)
		if p.sizeBytes != nil {
			ch <- prometheus.MustNewConstMetric(megaraidPDSizeDesc, prometheus.GaugeValue, *p.sizeBytes, c.id, p.drive)
		}
		if p.rebuild != nil {
			ch <- prometheus.MustNewConstMetric(megaraidPDRebuildDesc, prometheus.GaugeValue, *p.rebuild, c.id, p.drive)
		}
		for _, k := range megaraidPDCounters {
			if v, ok := p.counters[k.name]; ok {
				ch <- prometheus.MustNewConstMetric(megaraidPDCounterDescs[k.name], prometheus.GaugeValue, v, c.id, p.drive)
			}
		}
	}
}

func boolToFloat(b bool) float64 {
	if b {
		return 1
	}
	return 0
}

func queryMegaRAID() ([]megaraidController, error) {
	bin, err := findStorcli()
	if err != nil {
		return nil, err
	}
	ctlOut, err := runStorcli(bin, "/call", "show", "J")
	if err != nil {
		return nil, err
	}
	pdOut, err := runStorcli(bin, "/call/eall/sall", "show", "all", "J")
	if err != nil {
		return nil, err
	}
	rebuildOut, err := runStorcli(bin, "/call/eall/sall", "show", "rebuild", "J")
	if err != nil {
		return nil, err
	}
	return parseMegaRAID(ctlOut, pdOut, rebuildOut)
}

func findStorcli() (string, error) {
	for _, name := range storcliNames {
		if p, err := exec.LookPath(name); err == nil {
			return p, nil
		}
	}
	return "", exec.ErrNotFound
}

func runStorcli(bin string, args ...string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(context.Background(), storcliTimeout)
	defer cancel()

	cmd := exec.CommandContext(ctx, bin, args...)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err := cmd.Run()
	// storcli exits non-zero when a command fails for some controllers (e.g.
	// no enclosures) but still prints JSON describing each one; parse it and
	// look at each controller's Command Status instead.
	if stdout.Len() == 0 {
		if err != nil {
			return nil, fmt.Errorf("storcli %v: %w: %s", args, err, bytes.TrimSpace(stderr.Bytes()))
		}
		return nil, fmt.Errorf("storcli %v: empty output", args)
	}
	return stdout.Bytes(), nil
}

// --- storcli JSON shapes (subset) ---

type storcliOutput struct {
	Controllers []struct {
		CommandStatus struct {
			Controller *int   `json:"Controller"`
			Status     string `json:"Status"`
		} `json:"Command Status"`
		ResponseData json.RawMessage `json:"Response Data"`
	} `json:"Controllers"`
}

type storcliControllerData struct {
	ProductName    string `json:"Product Name"`
	SerialNumber   string `json:"Serial Number"`
	FWPackageBuild string `json:"FW Package Build"`
	VDList         []struct {
		DGVD  string `json:"DG/VD"`
		Type  string `json:"TYPE"`
		State string `json:"State"`
		Size  string `json:"Size"`
		Name  string `json:"Name"`
	} `json:"VD LIST"`
}

// storcliPDRow is one row of a drive list ("PD LIST" or "Drive /cX/eY/sZ").
type storcliPDRow struct {
	EIDSlt string          `json:"EID:Slt"`
	State  string          `json:"State"`
	DG     json.RawMessage `json:"DG"` // a number, or "-" when not in a drive group
	Size   string          `json:"Size"`
	Intf   string          `json:"Intf"`
	Med    string          `json:"Med"`
	Model  string          `json:"Model"`
}

type storcliPDState struct {
	MediaErrors        *float64 `json:"Media Error Count"`
	OtherErrors        *float64 `json:"Other Error Count"`
	PredictiveFailures *float64 `json:"Predictive Failure Count"`
	Temperature        string   `json:"Drive Temperature"`
	SmartAlert         string   `json:"S.M.A.R.T alert flagged by drive"`
}

type storcliPDAttributes struct {
	SN string `json:"SN"`
}

type storcliRebuild struct {
	DriveID  string          `json:"Drive-ID"`
	Progress json.RawMessage `json:"Progress%"` // "-" when idle; a number (or numeric string) while rebuilding
	Status   string          `json:"Status"`
}

// storcliDriveKey matches "Drive /c0/e252/s3", the key of one drive's row in
// "show all" output, and captures controller, enclosure and slot.
var storcliDriveKey = regexp.MustCompile(`^Drive /c(\d+)/e(\d+)/s(\d+)$`)

// storcliDriveID matches "/c0/e252/s3" in rebuild output.
var storcliDriveID = regexp.MustCompile(`^/c(\d+)/e(\d+)/s(\d+)$`)

func parseMegaRAID(ctlOut, pdOut, rebuildOut []byte) ([]megaraidController, error) {
	var ctl storcliOutput
	if err := json.Unmarshal(ctlOut, &ctl); err != nil {
		return nil, fmt.Errorf("storcli /call show: parse json: %w", err)
	}

	byID := map[string]*megaraidController{}
	var order []string
	for _, c := range ctl.Controllers {
		// A host with storcli but no controller answers with a failed status.
		if c.CommandStatus.Status != "Success" || c.CommandStatus.Controller == nil {
			continue
		}
		var data storcliControllerData
		if err := json.Unmarshal(c.ResponseData, &data); err != nil {
			return nil, fmt.Errorf("storcli /call show: parse controller data: %w", err)
		}
		id := strconv.Itoa(*c.CommandStatus.Controller)
		mc := &megaraidController{
			id:       id,
			model:    orNA(data.ProductName),
			serial:   orNA(strings.TrimSpace(data.SerialNumber)),
			firmware: orNA(data.FWPackageBuild),
		}
		for _, v := range data.VDList {
			dg, vd, _ := strings.Cut(v.DGVD, "/")
			mc.vds = append(mc.vds, megaraidVD{
				vd:         vd,
				driveGroup: dg,
				raidLevel:  v.Type,
				state:      v.State,
				name:       v.Name,
				sizeBytes:  parseStorcliSize(v.Size),
			})
		}
		byID[id] = mc
		order = append(order, id)
	}

	if err := parseMegaRAIDDrives(pdOut, byID); err != nil {
		return nil, err
	}
	if err := parseMegaRAIDRebuild(rebuildOut, byID); err != nil {
		return nil, err
	}

	out := make([]megaraidController, 0, len(order))
	for _, id := range order {
		out = append(out, *byID[id])
	}
	return out, nil
}

func parseMegaRAIDDrives(pdOut []byte, byID map[string]*megaraidController) error {
	var pd storcliOutput
	if err := json.Unmarshal(pdOut, &pd); err != nil {
		return fmt.Errorf("storcli show all: parse json: %w", err)
	}
	for _, c := range pd.Controllers {
		// Fails for a controller with no drives attached; nothing to report.
		if c.CommandStatus.Status != "Success" {
			continue
		}
		var data map[string]json.RawMessage
		if err := json.Unmarshal(c.ResponseData, &data); err != nil {
			return fmt.Errorf("storcli show all: parse drive data: %w", err)
		}
		keys := make([]string, 0, len(data))
		for k := range data {
			if storcliDriveKey.MatchString(k) {
				keys = append(keys, k)
			}
		}
		sort.Strings(keys)
		for _, k := range keys {
			m := storcliDriveKey.FindStringSubmatch(k)
			mc := byID[m[1]]
			if mc == nil {
				continue
			}
			var rows []storcliPDRow
			if err := json.Unmarshal(data[k], &rows); err != nil || len(rows) == 0 {
				return fmt.Errorf("storcli show all: parse %q: %v", k, err)
			}
			mc.pds = append(mc.pds, toMegaRAIDPD(m[2]+":"+m[3], rows[0], data, k))
		}
	}
	return nil
}

func toMegaRAIDPD(drive string, row storcliPDRow, data map[string]json.RawMessage, key string) megaraidPD {
	p := megaraidPD{
		drive:      drive,
		driveGroup: strings.Trim(string(row.DG), `"`),
		state:      row.State,
		model:      orNA(strings.TrimSpace(row.Model)),
		serial:     "N/A",
		media:      row.Med,
		intf:       row.Intf,
		sizeBytes:  parseStorcliSize(row.Size),
	}
	if p.driveGroup == "" {
		p.driveGroup = "-"
	}

	var detail map[string]json.RawMessage
	if raw, ok := data[key+" - Detailed Information"]; !ok || json.Unmarshal(raw, &detail) != nil {
		return p
	}
	prefix := strings.TrimPrefix(key, "Drive ") // "/c0/e252/s0"
	var attrs storcliPDAttributes
	if json.Unmarshal(detail["Drive "+prefix+" Device attributes"], &attrs) == nil {
		p.serial = orNA(strings.TrimSpace(attrs.SN))
	}
	var st storcliPDState
	if json.Unmarshal(detail["Drive "+prefix+" State"], &st) == nil {
		counters := map[string]float64{}
		set := func(name string, v *float64) {
			if v != nil {
				counters[name] = *v
			}
		}
		set("media_errors", st.MediaErrors)
		set("other_errors", st.OtherErrors)
		set("predictive_failures", st.PredictiveFailures)
		set("temperature_celsius", parseStorcliTemperature(st.Temperature))
		switch st.SmartAlert {
		case "Yes":
			counters["smart_alert"] = 1
		case "No":
			counters["smart_alert"] = 0
		}
		if len(counters) > 0 {
			p.counters = counters
		}
	}
	return p
}

func parseMegaRAIDRebuild(out []byte, byID map[string]*megaraidController) error {
	var rb storcliOutput
	if err := json.Unmarshal(out, &rb); err != nil {
		return fmt.Errorf("storcli show rebuild: parse json: %w", err)
	}
	for _, c := range rb.Controllers {
		if c.CommandStatus.Status != "Success" {
			continue
		}
		var rows []storcliRebuild
		if err := json.Unmarshal(c.ResponseData, &rows); err != nil {
			continue // not a drive list (e.g. an error object)
		}
		for _, r := range rows {
			if !strings.EqualFold(r.Status, "In progress") {
				continue
			}
			m := storcliDriveID.FindStringSubmatch(r.DriveID)
			if m == nil || byID[m[1]] == nil {
				continue
			}
			progress, err := strconv.ParseFloat(strings.TrimSpace(strings.Trim(string(r.Progress), `"`)), 64)
			if err != nil {
				continue
			}
			mc := byID[m[1]]
			drive := m[2] + ":" + m[3]
			for i := range mc.pds {
				if mc.pds[i].drive == drive {
					mc.pds[i].rebuild = &progress
				}
			}
		}
	}
	return nil
}

var storcliSizeUnits = map[string]float64{
	"B":  1,
	"KB": 1 << 10,
	"MB": 1 << 20,
	"GB": 1 << 30,
	"TB": 1 << 40,
	"PB": 1 << 50,
}

// parseStorcliSize turns "16.372 TB" into bytes. storcli's units are binary
// (a 6 TB disk shows as 5.457 TB).
func parseStorcliSize(s string) *float64 {
	f := strings.Fields(s)
	if len(f) != 2 {
		return nil
	}
	n, err := strconv.ParseFloat(f[0], 64)
	mult, ok := storcliSizeUnits[f[1]]
	if err != nil || !ok {
		return nil
	}
	v := n * mult
	return &v
}

// parseStorcliTemperature turns " 23C (73.40 F)" into 23.
func parseStorcliTemperature(s string) *float64 {
	s = strings.TrimSpace(s)
	i := strings.Index(s, "C")
	if i <= 0 {
		return nil
	}
	n, err := strconv.ParseFloat(s[:i], 64)
	if err != nil {
		return nil
	}
	return &n
}

func orNA(s string) string {
	if s == "" {
		return "N/A"
	}
	return s
}
