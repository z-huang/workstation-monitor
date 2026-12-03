package collector

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/prometheus/client_golang/prometheus"
)

const (
	smartRefreshInterval = 5 * time.Minute
	smartctlTimeout      = 10 * time.Second
)

var (
	smartInfoDesc = prometheus.NewDesc(
		prometheus.BuildFQName(namespace, "smart", "device_info"),
		"SMART device identity; value is always 1.",
		[]string{"device", "type", "model", "serial"}, nil,
	)
	smartPassedDesc = prometheus.NewDesc(
		prometheus.BuildFQName(namespace, "smart", "passed"),
		"Whether the device passed its overall SMART health assessment (1 = passed, 0 = failed).",
		[]string{"device", "type"}, nil,
	)
	smartCapacityBytesDesc = prometheus.NewDesc(
		prometheus.BuildFQName(namespace, "smart", "capacity_bytes"),
		"User-addressable capacity of the device in bytes.",
		[]string{"device", "type"}, nil,
	)
	smartTemperatureCelsiusDesc = prometheus.NewDesc(
		prometheus.BuildFQName(namespace, "smart", "temperature_celsius"),
		"Device temperature reported by SMART, in Celsius.",
		[]string{"device", "type"}, nil,
	)
	smartPowerOnHoursDesc = prometheus.NewDesc(
		prometheus.BuildFQName(namespace, "smart", "power_on_hours"),
		"Cumulative power-on time reported by SMART, in hours.",
		[]string{"device", "type"}, nil,
	)
	smartPowerCycleCountDesc = prometheus.NewDesc(
		prometheus.BuildFQName(namespace, "smart", "power_cycle_count"),
		"Number of power cycles reported by SMART.",
		[]string{"device", "type"}, nil,
	)
)

// smartExtraMetrics are the optional per-disk health gauges beyond the core
// set above. Each is exported only for devices that report it, keyed in
// smartDevice.extra by the metric's name after "smart_".
var smartExtraMetrics = []struct {
	name string
	help string
}{
	{"rotation_rate_rpm", "Spindle speed in RPM; 0 means a solid-state device (always 0 for NVMe)."},
	{"endurance_used_percent", "Share of the rated write endurance used, in percent; may exceed 100 (SSDs only)."},
	{"spare_available_percent", "Remaining spare blocks, in percent (SSDs only)."},
	{"spare_threshold_percent", "Spare level below which the device reports a failure, in percent (NVMe only)."},
	{"reallocated_sectors", "Sectors remapped to spare area (ATA attribute 5 raw value)."},
	{"pending_sectors", "Unstable sectors waiting to be remapped (ATA attribute 197 raw value)."},
	{"offline_uncorrectable_sectors", "Sectors that could not be read in offline scans (ATA attribute 198 raw value)."},
	{"reported_uncorrectable_errors", "Errors that ECC could not correct (ATA attribute 187 raw value)."},
	{"udma_crc_errors", "Interface CRC errors, usually a cable or backplane fault (ATA attribute 199 raw value)."},
	{"media_errors", "Unrecovered data integrity errors (NVMe)."},
	{"critical_warning", "NVMe critical warning bitmask; 0 means no warning."},
	{"unsafe_shutdowns", "Number of unsafe shutdowns (NVMe)."},
	{"data_read_bytes", "Total bytes read by the host (NVMe)."},
	{"data_written_bytes", "Total bytes written by the host (NVMe)."},
}

var smartExtraDescs = func() map[string]*prometheus.Desc {
	m := make(map[string]*prometheus.Desc, len(smartExtraMetrics))
	for _, e := range smartExtraMetrics {
		m[e.name] = prometheus.NewDesc(
			prometheus.BuildFQName(namespace, "smart", e.name),
			e.help, []string{"device", "type"}, nil,
		)
	}
	return m
}()

// smartATAAttributes maps the ATA attribute IDs we export to their metric.
var smartATAAttributes = map[int]string{
	5:   "reallocated_sectors",
	187: "reported_uncorrectable_errors",
	197: "pending_sectors",
	198: "offline_uncorrectable_sectors",
	199: "udma_crc_errors",
}

// nvmeDataUnitBytes is the size of one NVMe "data unit" (1000 × 512 bytes).
const nvmeDataUnitBytes = 512000

// smartDevice holds the SMART fields we export for one disk.
type smartDevice struct {
	device          string
	devType         string
	model           string
	serial          string
	capacityBytes   *float64
	passed          *bool
	temperature     *float64
	powerOnHours    *float64
	powerCycleCount *float64
	extra           map[string]float64
}

type smartSnapshot struct {
	at      time.Time
	devices []smartDevice
	err     error
}

// smartCache holds the most recent smartctl pass, filled by
// runSMARTRefresher. Each smartctl call takes up to a second or more per
// disk, so it is kept off the scrape path. Values may be up to one refresh
// interval old; before the first pass completes no SMART metrics are
// exported.
var smartCache struct {
	sync.RWMutex
	snap smartSnapshot
}

// runSMARTRefresher refreshes smartCache forever: one pass, then wait until
// smartRefreshInterval after that pass started.
func runSMARTRefresher(logger *slog.Logger) {
	for {
		start := time.Now()
		devices, err := querySMARTDevices()
		smartCache.Lock()
		smartCache.snap = smartSnapshot{at: start, devices: devices, err: err}
		smartCache.Unlock()
		if err != nil && !errors.Is(err, exec.ErrNotFound) {
			logger.Error("smart refresh failed", "err", err)
		} else {
			logger.Debug("smart refreshed", "devices", len(devices), "duration", time.Since(start))
		}
		time.Sleep(time.Until(start.Add(smartRefreshInterval)))
	}
}

// collectSMART reports per-disk SMART health from the last smartctl pass
// (see smartCache). Missing smartctl, an empty device list, or per-device
// permission errors are treated as "no metrics" rather than a hard
// collector failure.
func collectSMART(ch chan<- prometheus.Metric) error {
	smartCache.RLock()
	snap := smartCache.snap
	smartCache.RUnlock()

	if snap.err != nil {
		if errors.Is(snap.err, exec.ErrNotFound) {
			return nil
		}
		return snap.err
	}
	for _, d := range snap.devices {
		emitSMARTDevice(ch, d)
	}
	return nil
}

func emitSMARTDevice(ch chan<- prometheus.Metric, d smartDevice) {
	ch <- prometheus.MustNewConstMetric(smartInfoDesc, prometheus.GaugeValue, 1,
		d.device, d.devType, d.model, d.serial)
	if d.passed != nil {
		v := 0.0
		if *d.passed {
			v = 1
		}
		ch <- prometheus.MustNewConstMetric(smartPassedDesc, prometheus.GaugeValue, v, d.device, d.devType)
	}
	if d.capacityBytes != nil {
		ch <- prometheus.MustNewConstMetric(smartCapacityBytesDesc, prometheus.GaugeValue, *d.capacityBytes, d.device, d.devType)
	}
	if d.temperature != nil {
		ch <- prometheus.MustNewConstMetric(smartTemperatureCelsiusDesc, prometheus.GaugeValue, *d.temperature, d.device, d.devType)
	}
	if d.powerOnHours != nil {
		ch <- prometheus.MustNewConstMetric(smartPowerOnHoursDesc, prometheus.GaugeValue, *d.powerOnHours, d.device, d.devType)
	}
	if d.powerCycleCount != nil {
		ch <- prometheus.MustNewConstMetric(smartPowerCycleCountDesc, prometheus.GaugeValue, *d.powerCycleCount, d.device, d.devType)
	}
	for _, e := range smartExtraMetrics {
		if v, ok := d.extra[e.name]; ok {
			ch <- prometheus.MustNewConstMetric(smartExtraDescs[e.name], prometheus.GaugeValue, v, d.device, d.devType)
		}
	}
}

func querySMARTDevices() ([]smartDevice, error) {
	scanOut, err := runSmartctl("--scan", "-j")
	if err != nil {
		return nil, err
	}

	var scan smartctlScan
	if err := json.Unmarshal(scanOut, &scan); err != nil {
		return nil, fmt.Errorf("smartctl --scan: parse json: %w", err)
	}

	// Query all devices concurrently; each smartctl call blocks on device
	// I/O, so a sequential pass grows linearly with the number of disks.
	results := make([]*smartDevice, len(scan.Devices))
	var wg sync.WaitGroup
	for i, dev := range scan.Devices {
		wg.Add(1)
		go func() {
			defer wg.Done()
			d, err := querySMARTDevice(dev)
			if err != nil {
				// Permission denied / unsupported device — skip, don't fail the scrape.
				return
			}
			results[i] = &d
		}()
	}
	wg.Wait()

	var devices []smartDevice
	for _, d := range results {
		if d != nil {
			devices = append(devices, *d)
		}
	}
	return devices, nil
}

func querySMARTDevice(dev smartctlScanDevice) (smartDevice, error) {
	args := []string{"-HAi", "-j", dev.Name}
	// smartctl returns richer ATA-over-SCSI data when -d scsi is omitted.
	if dev.Type != "" && dev.Type != "scsi" {
		args = append(args, "-d", dev.Type)
	}

	out, err := runSmartctl(args...)
	if err != nil {
		return smartDevice{}, err
	}

	var raw smartctlInfo
	if err := json.Unmarshal(out, &raw); err != nil {
		return smartDevice{}, fmt.Errorf("smartctl %s: parse json: %w", dev.Name, err)
	}
	if raw.permissionDenied() {
		return smartDevice{}, fmt.Errorf("smartctl %s: permission denied", dev.Name)
	}

	return raw.toDevice(dev.Name, dev.Type), nil
}

func runSmartctl(args ...string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(context.Background(), smartctlTimeout)
	defer cancel()

	cmd := exec.CommandContext(ctx, "smartctl", args...)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err := cmd.Run()
	// smartctl uses non-zero exit bits for SMART failures / warnings while
	// still emitting useful JSON. Only treat a missing binary, timeout, or
	// empty stdout as a hard error here.
	if stdout.Len() == 0 {
		if err != nil {
			if errors.Is(err, exec.ErrNotFound) || errors.Is(ctx.Err(), context.DeadlineExceeded) {
				return nil, err
			}
			return nil, fmt.Errorf("smartctl %v: %w: %s", args, err, bytes.TrimSpace(stderr.Bytes()))
		}
		return nil, fmt.Errorf("smartctl %v: empty output", args)
	}
	return stdout.Bytes(), nil
}

// --- smartctl JSON shapes (subset) ---

type smartctlScan struct {
	Devices []smartctlScanDevice `json:"devices"`
}

type smartctlScanDevice struct {
	Name string `json:"name"`
	Type string `json:"type"`
}

type smartctlInfo struct {
	Smartctl struct {
		Messages []struct {
			String   string `json:"string"`
			Severity string `json:"severity"`
		} `json:"messages"`
		ExitStatus int `json:"exit_status"`
	} `json:"smartctl"`
	ModelName     string `json:"model_name"`
	SCSIModelName string `json:"scsi_model_name"`
	SerialNumber  string `json:"serial_number"`
	UserCapacity  *struct {
		Bytes *float64 `json:"bytes"`
	} `json:"user_capacity"`
	SmartStatus *struct {
		Passed *bool `json:"passed"`
	} `json:"smart_status"`
	Temperature *struct {
		Current *float64 `json:"current"`
	} `json:"temperature"`
	PowerOnTime *struct {
		Hours *float64 `json:"hours"`
	} `json:"power_on_time"`
	PowerCycleCount *float64 `json:"power_cycle_count"`
	RotationRate    *float64 `json:"rotation_rate"`
	EnduranceUsed   *struct {
		CurrentPercent *float64 `json:"current_percent"`
	} `json:"endurance_used"`
	SpareAvailable *struct {
		CurrentPercent   *float64 `json:"current_percent"`
		ThresholdPercent *float64 `json:"threshold_percent"`
	} `json:"spare_available"`
	ATASmartAttributes *struct {
		Table []struct {
			ID  int `json:"id"`
			Raw struct {
				Value  float64 `json:"value"`
				String string  `json:"string"`
			} `json:"raw"`
		} `json:"table"`
	} `json:"ata_smart_attributes"`
	NVMeHealth *struct {
		CriticalWarning  *float64 `json:"critical_warning"`
		MediaErrors      *float64 `json:"media_errors"`
		UnsafeShutdowns  *float64 `json:"unsafe_shutdowns"`
		DataUnitsRead    *float64 `json:"data_units_read"`
		DataUnitsWritten *float64 `json:"data_units_written"`
	} `json:"nvme_smart_health_information_log"`
}

// ataRawCount returns the count in an ATA attribute's raw field. Some vendors
// pack extra data into the high bytes of the raw value (smartctl then prints
// e.g. "235 (Average 267)"), so prefer the leading number of the string.
func ataRawCount(value float64, str string) float64 {
	if f := strings.Fields(str); len(f) > 0 {
		if n, err := strconv.ParseFloat(f[0], 64); err == nil {
			return n
		}
	}
	return value
}

func (i smartctlInfo) permissionDenied() bool {
	for _, m := range i.Smartctl.Messages {
		if m.Severity == "error" && strings.Contains(m.String, "Permission denied") {
			return true
		}
	}
	return false
}

func (i smartctlInfo) toDevice(name, typ string) smartDevice {
	model := i.ModelName
	if model == "" {
		model = i.SCSIModelName
	}
	if model == "" {
		model = "N/A"
	}
	serial := i.SerialNumber
	if serial == "" {
		serial = "N/A"
	}

	d := smartDevice{
		device:  name,
		devType: typ,
		model:   model,
		serial:  serial,
	}
	if i.UserCapacity != nil && i.UserCapacity.Bytes != nil {
		d.capacityBytes = i.UserCapacity.Bytes
	}
	if i.SmartStatus != nil && i.SmartStatus.Passed != nil {
		d.passed = i.SmartStatus.Passed
	}
	if i.Temperature != nil && i.Temperature.Current != nil {
		d.temperature = i.Temperature.Current
	}
	if i.PowerOnTime != nil && i.PowerOnTime.Hours != nil {
		d.powerOnHours = i.PowerOnTime.Hours
	}
	if i.PowerCycleCount != nil {
		d.powerCycleCount = i.PowerCycleCount
	}

	extra := map[string]float64{}
	set := func(name string, v *float64) {
		if v != nil {
			extra[name] = *v
		}
	}
	set("rotation_rate_rpm", i.RotationRate)
	if i.EnduranceUsed != nil {
		set("endurance_used_percent", i.EnduranceUsed.CurrentPercent)
	}
	if i.SpareAvailable != nil {
		set("spare_available_percent", i.SpareAvailable.CurrentPercent)
		set("spare_threshold_percent", i.SpareAvailable.ThresholdPercent)
	}
	if i.ATASmartAttributes != nil {
		for _, a := range i.ATASmartAttributes.Table {
			if name, ok := smartATAAttributes[a.ID]; ok {
				extra[name] = ataRawCount(a.Raw.Value, a.Raw.String)
			}
		}
	}
	// smartctl reports no rotation_rate for NVMe, which is always solid-state.
	if _, ok := extra["rotation_rate_rpm"]; !ok && typ == "nvme" {
		extra["rotation_rate_rpm"] = 0
	}
	if n := i.NVMeHealth; n != nil {
		set("critical_warning", n.CriticalWarning)
		set("media_errors", n.MediaErrors)
		set("unsafe_shutdowns", n.UnsafeShutdowns)
		if n.DataUnitsRead != nil {
			extra["data_read_bytes"] = *n.DataUnitsRead * nvmeDataUnitBytes
		}
		if n.DataUnitsWritten != nil {
			extra["data_written_bytes"] = *n.DataUnitsWritten * nvmeDataUnitBytes
		}
	}
	if len(extra) > 0 {
		d.extra = extra
	}
	return d
}
