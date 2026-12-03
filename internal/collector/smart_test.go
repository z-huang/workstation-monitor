package collector

import (
	"encoding/json"
	"testing"
)

func TestSmartctlInfoToDevice(t *testing.T) {
	passed := true
	capacity := 1000.0
	temp := 35.0
	hours := 1234.0
	cycles := 56.0

	info := smartctlInfo{
		ModelName:    "TEST-SSD",
		SerialNumber: "SN123",
		UserCapacity: &struct {
			Bytes *float64 `json:"bytes"`
		}{Bytes: &capacity},
		SmartStatus: &struct {
			Passed *bool `json:"passed"`
		}{Passed: &passed},
		Temperature: &struct {
			Current *float64 `json:"current"`
		}{Current: &temp},
		PowerOnTime: &struct {
			Hours *float64 `json:"hours"`
		}{Hours: &hours},
		PowerCycleCount: &cycles,
	}

	d := info.toDevice("/dev/sda", "scsi")
	if d.device != "/dev/sda" || d.devType != "scsi" {
		t.Fatalf("labels: got device=%q type=%q", d.device, d.devType)
	}
	if d.model != "TEST-SSD" || d.serial != "SN123" {
		t.Fatalf("identity: model=%q serial=%q", d.model, d.serial)
	}
	if d.passed == nil || !*d.passed {
		t.Fatal("expected passed=true")
	}
	if d.capacityBytes == nil || *d.capacityBytes != capacity {
		t.Fatalf("capacity: got %v", d.capacityBytes)
	}
	if d.temperature == nil || *d.temperature != temp {
		t.Fatalf("temperature: got %v", d.temperature)
	}
	if d.powerOnHours == nil || *d.powerOnHours != hours {
		t.Fatalf("power_on_hours: got %v", d.powerOnHours)
	}
	if d.powerCycleCount == nil || *d.powerCycleCount != cycles {
		t.Fatalf("power_cycle_count: got %v", d.powerCycleCount)
	}
}

func TestSmartctlInfoSCSIModelFallback(t *testing.T) {
	info := smartctlInfo{SCSIModelName: "SCSI-DISK"}
	d := info.toDevice("/dev/sdb", "scsi")
	if d.model != "SCSI-DISK" {
		t.Fatalf("expected SCSI model fallback, got %q", d.model)
	}
	if d.serial != "N/A" {
		t.Fatalf("expected N/A serial, got %q", d.serial)
	}
}

func TestSmartctlInfoPermissionDenied(t *testing.T) {
	info := smartctlInfo{}
	info.Smartctl.Messages = []struct {
		String   string `json:"string"`
		Severity string `json:"severity"`
	}{
		{String: "Smartctl open device: /dev/sda failed: Permission denied", Severity: "error"},
	}
	if !info.permissionDenied() {
		t.Fatal("expected permissionDenied")
	}
}

func TestParseSmartctlScanJSON(t *testing.T) {
	const raw = `{
		"devices": [
			{"name": "/dev/sda", "type": "scsi"},
			{"name": "/dev/nvme0", "type": "nvme"}
		]
	}`
	var scan smartctlScan
	if err := json.Unmarshal([]byte(raw), &scan); err != nil {
		t.Fatal(err)
	}
	if len(scan.Devices) != 2 {
		t.Fatalf("got %d devices", len(scan.Devices))
	}
	if scan.Devices[1].Name != "/dev/nvme0" || scan.Devices[1].Type != "nvme" {
		t.Fatalf("unexpected device: %+v", scan.Devices[1])
	}
}

func TestParseSmartctlInfoJSON(t *testing.T) {
	const raw = `{
		"model_name": "Samsung SSD",
		"serial_number": "ABC",
		"user_capacity": {"bytes": 512110190592},
		"smart_status": {"passed": true},
		"temperature": {"current": 42},
		"power_on_time": {"hours": 9001},
		"power_cycle_count": 88
	}`
	var info smartctlInfo
	if err := json.Unmarshal([]byte(raw), &info); err != nil {
		t.Fatal(err)
	}
	d := info.toDevice("/dev/nvme0n1", "nvme")
	if d.model != "Samsung SSD" || d.serial != "ABC" {
		t.Fatalf("identity: %+v", d)
	}
	if d.passed == nil || !*d.passed {
		t.Fatal("expected passed")
	}
	if d.capacityBytes == nil || *d.capacityBytes != 512110190592 {
		t.Fatalf("capacity: %v", d.capacityBytes)
	}
	if d.temperature == nil || *d.temperature != 42 {
		t.Fatalf("temp: %v", d.temperature)
	}
	if d.powerOnHours == nil || *d.powerOnHours != 9001 {
		t.Fatalf("hours: %v", d.powerOnHours)
	}
	if d.powerCycleCount == nil || *d.powerCycleCount != 88 {
		t.Fatalf("cycles: %v", d.powerCycleCount)
	}
}

func TestParseSmartctlExtraNVMe(t *testing.T) {
	const raw = `{
		"model_name": "NVMe SSD",
		"spare_available": {"current_percent": 54, "threshold_percent": 10},
		"endurance_used": {"current_percent": 7},
		"nvme_smart_health_information_log": {
			"critical_warning": 0, "media_errors": 7632, "unsafe_shutdowns": 93,
			"data_units_read": 2, "data_units_written": 3
		}
	}`
	var info smartctlInfo
	if err := json.Unmarshal([]byte(raw), &info); err != nil {
		t.Fatal(err)
	}
	d := info.toDevice("/dev/nvme0", "nvme")
	want := map[string]float64{
		"rotation_rate_rpm":       0,
		"spare_available_percent": 54,
		"spare_threshold_percent": 10,
		"endurance_used_percent":  7,
		"critical_warning":        0,
		"media_errors":            7632,
		"unsafe_shutdowns":        93,
		"data_read_bytes":         2 * 512000,
		"data_written_bytes":      3 * 512000,
	}
	if len(d.extra) != len(want) {
		t.Fatalf("extra: got %v, want %v", d.extra, want)
	}
	for k, v := range want {
		if got, ok := d.extra[k]; !ok || got != v {
			t.Errorf("%s: got %v (present %v), want %v", k, got, ok, v)
		}
	}
}

func TestParseSmartctlExtraATA(t *testing.T) {
	const raw = `{
		"model_name": "HDD",
		"rotation_rate": 7200,
		"ata_smart_attributes": {"table": [
			{"id": 5,   "raw": {"value": 8, "string": "8"}},
			{"id": 9,   "raw": {"value": 1000, "string": "1000"}},
			{"id": 197, "raw": {"value": 4294967298, "string": "2 (Min/Max 0/1)"}},
			{"id": 198, "raw": {"value": 0, "string": "0"}},
			{"id": 199, "raw": {"value": 11, "string": "11"}}
		]}
	}`
	var info smartctlInfo
	if err := json.Unmarshal([]byte(raw), &info); err != nil {
		t.Fatal(err)
	}
	d := info.toDevice("/dev/sda", "sat")
	want := map[string]float64{
		"rotation_rate_rpm":             7200,
		"reallocated_sectors":           8,
		"pending_sectors":               2,
		"offline_uncorrectable_sectors": 0,
		"udma_crc_errors":               11,
	}
	if len(d.extra) != len(want) {
		t.Fatalf("extra: got %v, want %v", d.extra, want)
	}
	for k, v := range want {
		if got := d.extra[k]; got != v {
			t.Errorf("%s: got %v, want %v", k, got, v)
		}
	}
}

func TestSmartExtraMetricsHaveDescs(t *testing.T) {
	for _, name := range smartATAAttributes {
		if smartExtraDescs[name] == nil {
			t.Errorf("ATA attribute metric %q has no desc", name)
		}
	}
}
