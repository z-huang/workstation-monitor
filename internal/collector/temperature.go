package collector

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/prometheus/client_golang/prometheus"
)

const hwmonRoot = "/sys/class/hwmon"

var (
	temperatureCelsiusDesc = prometheus.NewDesc(
		prometheus.BuildFQName(namespace, "temperature", "celsius"),
		"Current hardware sensor temperature in Celsius.",
		[]string{"chip", "sensor"}, nil,
	)
	temperatureHighCelsiusDesc = prometheus.NewDesc(
		prometheus.BuildFQName(namespace, "temperature", "high_celsius"),
		"High threshold for a hardware sensor temperature in Celsius (0 if unknown).",
		[]string{"chip", "sensor"}, nil,
	)
	temperatureCriticalCelsiusDesc = prometheus.NewDesc(
		prometheus.BuildFQName(namespace, "temperature", "critical_celsius"),
		"Critical threshold for a hardware sensor temperature in Celsius (0 if unknown).",
		[]string{"chip", "sensor"}, nil,
	)
)

// collectTemperature reports per-sensor temperatures from hwmon sysfs
// (CPU, NIC, motherboard, ...). Dual-socket machines expose multiple
// chips with the same name (e.g. two "coretemp"); those get a .N suffix
// so Prometheus label sets stay unique.
func collectTemperature(ch chan<- prometheus.Metric) error {
	chips, err := listHwmonChips()
	if err != nil {
		return err
	}
	if len(chips) == 0 {
		return collectThermalZones(ch)
	}

	nameCount := make(map[string]int, len(chips))
	for _, c := range chips {
		nameCount[c.name]++
	}
	nameIndex := make(map[string]int, len(chips))

	for _, c := range chips {
		chip := c.name
		if nameCount[c.name] > 1 {
			chip = fmt.Sprintf("%s.%d", c.name, nameIndex[c.name])
			nameIndex[c.name]++
		}
		if err := emitHwmonChip(ch, chip, c.dir); err != nil {
			return err
		}
	}
	return nil
}

type hwmonChip struct {
	name string
	dir  string
}

func listHwmonChips() ([]hwmonChip, error) {
	entries, err := os.ReadDir(hwmonRoot)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, fmt.Errorf("readdir %s: %w", hwmonRoot, err)
	}

	var chips []hwmonChip
	for _, e := range entries {
		if !strings.HasPrefix(e.Name(), "hwmon") {
			continue
		}
		dir := filepath.Join(hwmonRoot, e.Name())
		// Prefer chips that actually expose a temperature input.
		matches, _ := filepath.Glob(filepath.Join(dir, "temp*_input"))
		if len(matches) == 0 {
			matches, _ = filepath.Glob(filepath.Join(dir, "device", "temp*_input"))
			if len(matches) == 0 {
				continue
			}
			dir = filepath.Join(dir, "device")
		}
		name := readTrimmed(filepath.Join(dir, "name"))
		if name == "" {
			name = e.Name()
		}
		chips = append(chips, hwmonChip{name: name, dir: dir})
	}
	return chips, nil
}

func emitHwmonChip(ch chan<- prometheus.Metric, chip, dir string) error {
	inputs, err := filepath.Glob(filepath.Join(dir, "temp*_input"))
	if err != nil {
		return fmt.Errorf("glob %s/temp*_input: %w", dir, err)
	}
	for _, input := range inputs {
		base := strings.TrimSuffix(filepath.Base(input), "_input") // temp1
		sensor := readTrimmed(filepath.Join(dir, base+"_label"))
		if sensor == "" {
			sensor = base
		} else {
			sensor = normalizeSensorLabel(sensor)
		}

		temp, err := readMillidegree(input)
		if err != nil {
			continue
		}
		high, _ := readMillidegree(filepath.Join(dir, base+"_max"))
		crit, _ := readMillidegree(filepath.Join(dir, base+"_crit"))

		ch <- prometheus.MustNewConstMetric(temperatureCelsiusDesc, prometheus.GaugeValue, temp, chip, sensor)
		ch <- prometheus.MustNewConstMetric(temperatureHighCelsiusDesc, prometheus.GaugeValue, high, chip, sensor)
		ch <- prometheus.MustNewConstMetric(temperatureCriticalCelsiusDesc, prometheus.GaugeValue, crit, chip, sensor)
	}
	return nil
}

// collectThermalZones is a fallback for boards without hwmon (e.g. some
// Raspberry Pi images) that only expose /sys/class/thermal.
func collectThermalZones(ch chan<- prometheus.Metric) error {
	zones, err := filepath.Glob("/sys/class/thermal/thermal_zone*/")
	if err != nil {
		return fmt.Errorf("glob thermal_zone: %w", err)
	}
	for _, zone := range zones {
		name := readTrimmed(filepath.Join(zone, "type"))
		if name == "" {
			name = filepath.Base(zone)
		}
		temp, err := readMillidegree(filepath.Join(zone, "temp"))
		if err != nil {
			continue
		}
		ch <- prometheus.MustNewConstMetric(temperatureCelsiusDesc, prometheus.GaugeValue, temp, name, "temp")
		ch <- prometheus.MustNewConstMetric(temperatureHighCelsiusDesc, prometheus.GaugeValue, 0, name, "temp")
		ch <- prometheus.MustNewConstMetric(temperatureCriticalCelsiusDesc, prometheus.GaugeValue, 0, name, "temp")
	}
	return nil
}

func normalizeSensorLabel(s string) string {
	return strings.Join(strings.Fields(strings.ToLower(s)), "_")
}

func readTrimmed(path string) string {
	b, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(b))
}

func readMillidegree(path string) (float64, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return 0, err
	}
	v, err := strconv.ParseFloat(strings.TrimSpace(string(b)), 64)
	if err != nil {
		return 0, err
	}
	return v / 1000.0, nil
}
