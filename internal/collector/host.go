package collector

import (
	"fmt"
	"os"
	"os/exec"
	"regexp"
	"strings"

	"github.com/NVIDIA/go-nvml/pkg/nvml"
	"github.com/prometheus/client_golang/prometheus"
	"github.com/shirou/gopsutil/v4/cpu"
	"github.com/shirou/gopsutil/v4/host"
)

// rebootRequiredPath is created by Debian/Ubuntu package hooks (kernel,
// libc, microcode, ...) when an upgrade needs a reboot to take effect, and
// removed at boot.
const rebootRequiredPath = "/var/run/reboot-required"

var (
	hostUptimeDesc = prometheus.NewDesc(
		prometheus.BuildFQName(namespace, "host", "uptime_seconds"),
		"Time since the host booted, in seconds.",
		nil, nil,
	)
	hostRebootRequiredDesc = prometheus.NewDesc(
		prometheus.BuildFQName(namespace, "host", "reboot_required"),
		"Whether "+rebootRequiredPath+" exists (1) or not (0).",
		nil, nil,
	)
	hostInfoDesc = prometheus.NewDesc(
		prometheus.BuildFQName(namespace, "host", "info"),
		"Host information, value is always 1.",
		[]string{
			"hostname", "os", "platform", "platform_version", "os_pretty_name",
			"kernel_version", "architecture", "cpu_model", "cuda_version",
		}, nil,
	)

	// Newer nvidia-smi prints "CUDA UMD Version:"; older builds used "CUDA Version:".
	cudaVersionRe = regexp.MustCompile(`CUDA(?: UMD)? Version:\s*([\d.]+)`)
)

func collectHost(ch chan<- prometheus.Metric) error {
	info, err := host.Info()
	if err != nil {
		return fmt.Errorf("host.Info: %w", err)
	}

	ch <- prometheus.MustNewConstMetric(hostUptimeDesc, prometheus.GaugeValue, float64(info.Uptime))
	ch <- prometheus.MustNewConstMetric(hostRebootRequiredDesc, prometheus.GaugeValue, rebootRequired())
	ch <- prometheus.MustNewConstMetric(
		hostInfoDesc, prometheus.GaugeValue, 1,
		info.Hostname, info.OS, info.Platform, info.PlatformVersion, osPrettyName(),
		info.KernelVersion, info.KernelArch, cpuModel(), cudaVersion(),
	)

	return nil
}

// rebootRequired returns 1 if rebootRequiredPath exists, else 0.
func rebootRequired() float64 {
	if _, err := os.Stat(rebootRequiredPath); err == nil {
		return 1
	}
	return 0
}

// osPrettyName returns PRETTY_NAME from /etc/os-release (e.g. "Ubuntu 24.04.4 LTS"),
// or empty if the file is missing or the field is unset.
func osPrettyName() string {
	data, err := os.ReadFile("/etc/os-release")
	if err != nil {
		return ""
	}
	for _, line := range strings.Split(string(data), "\n") {
		key, val, ok := strings.Cut(line, "=")
		if !ok || key != "PRETTY_NAME" {
			continue
		}
		return strings.Trim(val, `"'`)
	}
	return ""
}

// cpuModel returns the CPU model name, or empty if the info is unavailable.
// x86 reports one model name for every core. ARM chips may mix core types
// (spark's GB10 has Cortex-A725 and Cortex-X925), so each distinct name is
// listed in core order: "Cortex-A725 + Cortex-X925".
func cpuModel() string {
	infos, err := cpu.Info()
	if err != nil {
		return ""
	}
	return cpuModelName(infos)
}

func cpuModelName(infos []cpu.InfoStat) string {
	var names []string
	seen := map[string]bool{}
	for _, info := range infos {
		name := strings.TrimSpace(info.ModelName)
		if name == "Undefined" && info.Model != "" {
			// gopsutil's ARM table lacks this part: keep the part number so it can be looked up.
			name = strings.TrimSpace(info.VendorID + " " + info.Model)
		}
		if name == "" || seen[name] {
			continue
		}
		seen[name] = true
		names = append(names, name)
	}
	return strings.Join(names, " + ")
}

// cudaVersion returns the maximum CUDA version supported by the installed
// NVIDIA driver, or empty if neither NVML nor nvidia-smi can report one.
// Prefer NVML; fall back to parsing nvidia-smi (which newer drivers label
// as "CUDA UMD Version" rather than "CUDA Version").
func cudaVersion() string {
	if v := cudaVersionFromNVML(); v != "" {
		return v
	}
	return cudaVersionFromSMI()
}

func cudaVersionFromNVML() string {
	ret := nvml.Init()
	if ret != nvml.SUCCESS {
		return ""
	}
	defer nvml.Shutdown()

	version, ret := nvml.SystemGetCudaDriverVersion()
	if ret != nvml.SUCCESS {
		return ""
	}
	return fmt.Sprintf("%d.%d", version/1000, (version%1000)/10)
}

func cudaVersionFromSMI() string {
	out, err := exec.Command("nvidia-smi").Output()
	if err != nil {
		return ""
	}
	m := cudaVersionRe.FindSubmatch(out)
	if m == nil {
		return ""
	}
	return string(m[1])
}
