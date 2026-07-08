package collector

import (
	"fmt"
	"strconv"

	"github.com/NVIDIA/go-nvml/pkg/nvml"
	"github.com/prometheus/client_golang/prometheus"
)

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

	for i := range count {
		device, ret := nvml.DeviceGetHandleByIndex(i)
		if ret != nvml.SUCCESS {
			return fmt.Errorf("nvml.DeviceGetHandleByIndex(%d): %s", i, nvml.ErrorString(ret))
		}
		collectGPUDevice(ch, device, i)
	}

	return nil
}

// collectGPUDevice emits the metrics for a single GPU. Individual
// properties that NVML reports as unsupported on this device or driver
// (e.g. fan speed on fanless server GPUs) are skipped rather than failing
// the whole collector.
func collectGPUDevice(ch chan<- prometheus.Metric, device nvml.Device, index int) {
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
}
