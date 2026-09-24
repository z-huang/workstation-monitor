package collector

import (
	"errors"
	"fmt"
	"math"
	"os"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/NVIDIA/go-nvml/pkg/nvml"
	"github.com/prometheus/client_golang/prometheus"
	"github.com/shirou/gopsutil/v3/process"
)

// maxGPUProcessCommandLen caps the command label on gpu_process_info so a
// long argv cannot blow up Prometheus label cardinality / series size.
const maxGPUProcessCommandLen = 512

var (
	gpuInfoDesc = prometheus.NewDesc(
		prometheus.BuildFQName(namespace, "gpu", "info"),
		"GPU information, value is always 1.",
		[]string{"index", "uuid", "name"}, nil,
	)
	gpuTemperatureDesc = prometheus.NewDesc(
		prometheus.BuildFQName(namespace, "gpu", "temperature_celsius"),
		"GPU temperature, in degrees Celsius.",
		[]string{"index", "uuid"}, nil,
	)
	gpuUtilizationDesc = prometheus.NewDesc(
		prometheus.BuildFQName(namespace, "gpu", "utilization_percent"),
		"GPU compute utilization percentage.",
		[]string{"index", "uuid"}, nil,
	)
	gpuMemoryUtilizationDesc = prometheus.NewDesc(
		prometheus.BuildFQName(namespace, "gpu", "memory_utilization_percent"),
		"GPU memory controller utilization percentage.",
		[]string{"index", "uuid"}, nil,
	)
	gpuMemoryTotalDesc = prometheus.NewDesc(
		prometheus.BuildFQName(namespace, "gpu", "memory_total_bytes"),
		"Total GPU memory, in bytes.",
		[]string{"index", "uuid"}, nil,
	)
	gpuMemoryUsedDesc = prometheus.NewDesc(
		prometheus.BuildFQName(namespace, "gpu", "memory_used_bytes"),
		"Used GPU memory, in bytes.",
		[]string{"index", "uuid"}, nil,
	)
	gpuMemoryFreeDesc = prometheus.NewDesc(
		prometheus.BuildFQName(namespace, "gpu", "memory_free_bytes"),
		"Free GPU memory, in bytes.",
		[]string{"index", "uuid"}, nil,
	)
	gpuPowerDrawDesc = prometheus.NewDesc(
		prometheus.BuildFQName(namespace, "gpu", "power_draw_watts"),
		"Current GPU power draw, in watts.",
		[]string{"index", "uuid"}, nil,
	)
	gpuPowerLimitDesc = prometheus.NewDesc(
		prometheus.BuildFQName(namespace, "gpu", "power_limit_watts"),
		"GPU power limit, in watts.",
		[]string{"index", "uuid"}, nil,
	)
	gpuFanSpeedDesc = prometheus.NewDesc(
		prometheus.BuildFQName(namespace, "gpu", "fan_speed_percent"),
		"GPU fan speed as a percentage of maximum.",
		[]string{"index", "uuid"}, nil,
	)
	gpuClockSMDesc = prometheus.NewDesc(
		prometheus.BuildFQName(namespace, "gpu", "clock_sm_mhz"),
		"GPU streaming multiprocessor clock speed, in MHz.",
		[]string{"index", "uuid"}, nil,
	)
	gpuClockMemoryDesc = prometheus.NewDesc(
		prometheus.BuildFQName(namespace, "gpu", "clock_memory_mhz"),
		"GPU memory clock speed, in MHz.",
		[]string{"index", "uuid"}, nil,
	)
	gpuProcessMemoryUsedDesc = prometheus.NewDesc(
		prometheus.BuildFQName(namespace, "gpu", "process_memory_used_bytes"),
		"GPU memory used by a single process, in bytes.",
		[]string{"index", "uuid", "pid", "process", "uid", "user", "type"}, nil,
	)
	gpuProcessInfoDesc = prometheus.NewDesc(
		prometheus.BuildFQName(namespace, "gpu", "process_info"),
		"GPU process host metadata, value is always 1.",
		[]string{"index", "uuid", "pid", "process", "uid", "user", "type", "status", "command"}, nil,
	)
	gpuProcessCPUPercentDesc = prometheus.NewDesc(
		prometheus.BuildFQName(namespace, "gpu", "process_cpu_percent"),
		"Instantaneous host CPU usage percentage of a GPU process since the previous scrape (100 = one fully busy core).",
		[]string{"index", "uuid", "pid", "process", "uid", "user", "type"}, nil,
	)
	gpuProcessRSSMemoryDesc = prometheus.NewDesc(
		prometheus.BuildFQName(namespace, "gpu", "process_rss_memory_bytes"),
		"Host resident memory used by a GPU process, in bytes.",
		[]string{"index", "uuid", "pid", "process", "uid", "user", "type"}, nil,
	)
	gpuProcessHostMemoryPercentDesc = prometheus.NewDesc(
		prometheus.BuildFQName(namespace, "gpu", "process_host_memory_percent"),
		"Host memory usage of a GPU process as a percentage of system RAM.",
		[]string{"index", "uuid", "pid", "process", "uid", "user", "type"}, nil,
	)
	gpuProcessRunningSecondsDesc = prometheus.NewDesc(
		prometheus.BuildFQName(namespace, "gpu", "process_running_seconds"),
		"Wall time since a GPU process started, in seconds.",
		[]string{"index", "uuid", "pid", "process", "uid", "user", "type"}, nil,
	)
	gpuProcessSMUtilizationDesc = prometheus.NewDesc(
		prometheus.BuildFQName(namespace, "gpu", "process_sm_utilization_percent"),
		"GPU streaming multiprocessor utilization of a single process.",
		[]string{"index", "uuid", "pid", "process", "uid", "user"}, nil,
	)
	gpuProcessMemoryUtilizationDesc = prometheus.NewDesc(
		prometheus.BuildFQName(namespace, "gpu", "process_memory_utilization_percent"),
		"GPU memory controller utilization of a single process.",
		[]string{"index", "uuid", "pid", "process", "uid", "user"}, nil,
	)
	gpuProcessEncoderUtilizationDesc = prometheus.NewDesc(
		prometheus.BuildFQName(namespace, "gpu", "process_encoder_utilization_percent"),
		"GPU encoder utilization of a single process.",
		[]string{"index", "uuid", "pid", "process", "uid", "user"}, nil,
	)
	gpuProcessDecoderUtilizationDesc = prometheus.NewDesc(
		prometheus.BuildFQName(namespace, "gpu", "process_decoder_utilization_percent"),
		"GPU decoder utilization of a single process.",
		[]string{"index", "uuid", "pid", "process", "uid", "user"}, nil,
	)
	gpuUserMemoryUsedDesc = prometheus.NewDesc(
		prometheus.BuildFQName(namespace, "gpu", "user_memory_used_bytes"),
		"Total GPU memory used across all GPUs and processes owned by a user, in bytes.",
		[]string{"uid", "user"}, nil,
	)
)

// collectGPU reports per-GPU utilization, memory, power and clock metrics
// via NVML (the library nvidia-smi itself is built on). Hosts without an
// NVIDIA driver are skipped without error.
func collectGPU(ch chan<- prometheus.Metric) error {
	ret := nvml.Init()
	switch ret {
	case nvml.SUCCESS:
	case nvml.ERROR_LIBRARY_NOT_FOUND:
		return nil
	default:
		return fmt.Errorf("nvml.Init: %s", nvml.ErrorString(ret))
	}
	defer nvml.Shutdown()

	count, ret := nvml.DeviceGetCount()
	if ret != nvml.SUCCESS {
		return fmt.Errorf("nvml.DeviceGetCount: %s", nvml.ErrorString(ret))
	}

	userMemory := make(map[string]uint64) // keyed by uid
	userNames := make(map[string]string)  // uid -> username
	var errs []error
	for i := range count {
		device, ret := nvml.DeviceGetHandleByIndex(i)
		if ret != nvml.SUCCESS {
			// A GPU that has fallen off the bus (XID error, fallen-off
			// PCIe link) fails here while its healthy siblings keep
			// working, so record the failure and carry on instead of
			// dropping every later device from the scrape.
			errs = append(errs, fmt.Errorf("nvml.DeviceGetHandleByIndex(%d): %s", i, nvml.ErrorString(ret)))
			continue
		}
		collectGPUDevice(ch, device, i, userMemory, userNames)
	}

	for uid, used := range userMemory {
		ch <- prometheus.MustNewConstMetric(gpuUserMemoryUsedDesc, prometheus.GaugeValue, float64(used), uid, userNames[uid])
	}

	return errors.Join(errs...)
}

// collectGPUDevice emits the metrics for a single GPU. Individual
// properties that NVML reports as unsupported on this device or driver
// (e.g. fan speed on fanless server GPUs) are skipped rather than failing
// the whole collector. Per-process GPU memory is also added into
// userMemory, keyed by owner uid, so the caller can emit a cross-device
// total per user once all devices have been visited.
func collectGPUDevice(ch chan<- prometheus.Metric, device nvml.Device, index int, userMemory map[string]uint64, userNames map[string]string) {
	idx := strconv.Itoa(index)

	uuid, ret := device.GetUUID()
	if ret != nvml.SUCCESS {
		uuid = ""
	}
	name, ret := device.GetName()
	if ret != nvml.SUCCESS {
		name = ""
	}
	ch <- prometheus.MustNewConstMetric(gpuInfoDesc, prometheus.GaugeValue, 1, idx, uuid, name)

	if temp, ret := device.GetTemperature(nvml.TEMPERATURE_GPU); ret == nvml.SUCCESS {
		ch <- prometheus.MustNewConstMetric(gpuTemperatureDesc, prometheus.GaugeValue, float64(temp), idx, uuid)
	}
	if util, ret := device.GetUtilizationRates(); ret == nvml.SUCCESS {
		ch <- prometheus.MustNewConstMetric(gpuUtilizationDesc, prometheus.GaugeValue, float64(util.Gpu), idx, uuid)
		ch <- prometheus.MustNewConstMetric(gpuMemoryUtilizationDesc, prometheus.GaugeValue, float64(util.Memory), idx, uuid)
	}
	if mem, ret := device.GetMemoryInfo(); ret == nvml.SUCCESS {
		ch <- prometheus.MustNewConstMetric(gpuMemoryTotalDesc, prometheus.GaugeValue, float64(mem.Total), idx, uuid)
		ch <- prometheus.MustNewConstMetric(gpuMemoryUsedDesc, prometheus.GaugeValue, float64(mem.Used), idx, uuid)
		ch <- prometheus.MustNewConstMetric(gpuMemoryFreeDesc, prometheus.GaugeValue, float64(mem.Free), idx, uuid)
	}
	if power, ret := device.GetPowerUsage(); ret == nvml.SUCCESS {
		ch <- prometheus.MustNewConstMetric(gpuPowerDrawDesc, prometheus.GaugeValue, float64(power)/1000, idx, uuid)
	}
	if limit, ret := device.GetEnforcedPowerLimit(); ret == nvml.SUCCESS {
		ch <- prometheus.MustNewConstMetric(gpuPowerLimitDesc, prometheus.GaugeValue, float64(limit)/1000, idx, uuid)
	}
	if fan, ret := device.GetFanSpeed(); ret == nvml.SUCCESS {
		ch <- prometheus.MustNewConstMetric(gpuFanSpeedDesc, prometheus.GaugeValue, float64(fan), idx, uuid)
	}
	if clock, ret := device.GetClockInfo(nvml.CLOCK_SM); ret == nvml.SUCCESS {
		ch <- prometheus.MustNewConstMetric(gpuClockSMDesc, prometheus.GaugeValue, float64(clock), idx, uuid)
	}
	if clock, ret := device.GetClockInfo(nvml.CLOCK_MEM); ret == nvml.SUCCESS {
		ch <- prometheus.MustNewConstMetric(gpuClockMemoryDesc, prometheus.GaugeValue, float64(clock), idx, uuid)
	}

	if procs, ret := device.GetComputeRunningProcesses(); ret == nvml.SUCCESS {
		for _, p := range procs {
			emitGPUProcess(ch, idx, uuid, p, "compute", userMemory, userNames)
		}
	}
	if procs, ret := device.GetGraphicsRunningProcesses(); ret == nvml.SUCCESS {
		for _, p := range procs {
			emitGPUProcess(ch, idx, uuid, p, "graphics", userMemory, userNames)
		}
	}
	if samples, ret := device.GetProcessUtilization(0); ret == nvml.SUCCESS {
		emitGPUProcessUtilization(ch, idx, uuid, samples)
	}
}

// emitGPUProcess reports the GPU memory used by a single process running on
// a device, plus host-side process stats (status, command, CPU, RSS,
// running time) matching workstation-monitor's gpu_process fields. type
// distinguishes compute (CUDA) from graphics contexts, since the same pid
// can in principle show up in both lists. Its memory is also added into
// userMemory under the process owner's uid.
func emitGPUProcess(ch chan<- prometheus.Metric, idx, uuid string, p nvml.ProcessInfo, kind string, userMemory map[string]uint64, userNames map[string]string) {
	pid := strconv.Itoa(int(p.Pid))
	name, ret := nvml.SystemGetProcessName(int(p.Pid))
	if ret != nvml.SUCCESS {
		name = ""
	}
	ownerUID, ownerName := processOwner(p.Pid)
	labels := []string{idx, uuid, pid, name, ownerUID, ownerName, kind}

	if p.UsedGpuMemory != math.MaxUint64 {
		ch <- prometheus.MustNewConstMetric(gpuProcessMemoryUsedDesc, prometheus.GaugeValue,
			float64(p.UsedGpuMemory), labels...)
		if ownerUID != "" {
			userMemory[ownerUID] += p.UsedGpuMemory
			userNames[ownerUID] = ownerName
		}
	}

	emitGPUProcessHost(ch, labels, p.Pid)
}

// emitGPUProcessHost reports host-side stats for a GPU process: an info
// metric carrying status and command labels, plus CPU%, RSS, host memory
// percent, and running time. Missing /proc data (process already exited)
// simply skips the host metrics without failing the scrape.
func emitGPUProcessHost(ch chan<- prometheus.Metric, labels []string, pid uint32) {
	proc, ok := cachedProcess(int32(pid))
	if !ok {
		return
	}

	status := processStatus(proc)
	command := processCommand(proc)
	infoLabels := append(append([]string{}, labels...), status, command)
	ch <- prometheus.MustNewConstMetric(gpuProcessInfoDesc, prometheus.GaugeValue, 1, infoLabels...)

	if pct, err := instantCPUPercent(proc); err == nil {
		ch <- prometheus.MustNewConstMetric(gpuProcessCPUPercentDesc, prometheus.GaugeValue, pct, labels...)
	}
	if mi, err := proc.MemoryInfo(); err == nil && mi != nil {
		ch <- prometheus.MustNewConstMetric(gpuProcessRSSMemoryDesc, prometheus.GaugeValue, float64(mi.RSS), labels...)
	}
	if pct, err := proc.MemoryPercent(); err == nil {
		ch <- prometheus.MustNewConstMetric(gpuProcessHostMemoryPercentDesc, prometheus.GaugeValue, float64(pct), labels...)
	}
	if createMs, err := proc.CreateTime(); err == nil && createMs > 0 {
		running := time.Since(time.UnixMilli(createMs)).Seconds()
		if running < 0 {
			running = 0
		}
		ch <- prometheus.MustNewConstMetric(gpuProcessRunningSecondsDesc, prometheus.GaugeValue, running, labels...)
	}
}

// processStatus returns a psutil-style status name for labels, falling back
// to the raw gopsutil code when unknown.
func processStatus(p *process.Process) string {
	statuses, err := p.Status()
	if err != nil || len(statuses) == 0 {
		return ""
	}
	switch statuses[0] {
	case "R":
		return "running"
	case "S":
		return "sleeping"
	case "D":
		return "disk-sleep"
	case "T":
		return "stopped"
	case "t":
		return "tracing-stop"
	case "Z":
		return "zombie"
	case "X", "x":
		return "dead"
	case "I":
		return "idle"
	case "K":
		return "wake-kill"
	case "W":
		return "waking"
	case "P":
		return "parked"
	default:
		return statuses[0]
	}
}

// processCommand returns the process cmdline, truncated to
// maxGPUProcessCommandLen runes so Prometheus labels stay bounded.
func processCommand(p *process.Process) string {
	cmd, err := p.Cmdline()
	if err != nil || cmd == "" {
		if name, err := p.Name(); err == nil {
			return truncateRunes(name, maxGPUProcessCommandLen)
		}
		return ""
	}
	return truncateRunes(cmd, maxGPUProcessCommandLen)
}

func truncateRunes(s string, max int) string {
	if max <= 0 || utf8.RuneCountInString(s) <= max {
		return s
	}
	runes := []rune(s)
	return string(runes[:max])
}

// emitGPUProcessUtilization reports the latest NVML utilization sample for
// each process on a device. NVML retains a short sample history, so keeping
// only the newest sample per PID prevents duplicate Prometheus time series
// during a scrape.
func emitGPUProcessUtilization(ch chan<- prometheus.Metric, idx, uuid string, samples []nvml.ProcessUtilizationSample) {
	latest := make(map[uint32]nvml.ProcessUtilizationSample, len(samples))
	for _, sample := range samples {
		previous, exists := latest[sample.Pid]
		if !exists || sample.TimeStamp >= previous.TimeStamp {
			latest[sample.Pid] = sample
		}
	}

	for _, sample := range latest {
		pid := strconv.Itoa(int(sample.Pid))
		name, ret := nvml.SystemGetProcessName(int(sample.Pid))
		if ret != nvml.SUCCESS {
			name = ""
		}
		ownerUID, ownerName := processOwner(sample.Pid)
		labels := []string{idx, uuid, pid, name, ownerUID, ownerName}
		ch <- prometheus.MustNewConstMetric(gpuProcessSMUtilizationDesc, prometheus.GaugeValue, float64(sample.SmUtil), labels...)
		ch <- prometheus.MustNewConstMetric(gpuProcessMemoryUtilizationDesc, prometheus.GaugeValue, float64(sample.MemUtil), labels...)
		ch <- prometheus.MustNewConstMetric(gpuProcessEncoderUtilizationDesc, prometheus.GaugeValue, float64(sample.EncUtil), labels...)
		ch <- prometheus.MustNewConstMetric(gpuProcessDecoderUtilizationDesc, prometheus.GaugeValue, float64(sample.DecUtil), labels...)
	}
}

// processOwner resolves the uid and username owning pid by reading its real
// UID out of /proc/<pid>/status. Both are empty if the process has already
// exited; name is empty if the uid has no corresponding local user (e.g. a
// container using a uid not known on the host).
func processOwner(pid uint32) (uid, name string) {
	data, err := os.ReadFile(fmt.Sprintf("/proc/%d/status", pid))
	if err != nil {
		return "", ""
	}
	for line := range strings.SplitSeq(string(data), "\n") {
		if uidField, ok := strings.CutPrefix(line, "Uid:"); ok {
			fields := strings.Fields(uidField)
			if len(fields) == 0 {
				return "", ""
			}
			return fields[0], userName(fields[0])
		}
	}
	return "", ""
}
