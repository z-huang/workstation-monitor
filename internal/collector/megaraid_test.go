package collector

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/prometheus/client_golang/prometheus"
	dto "github.com/prometheus/client_model/go"
)

func readMegaRAIDFixture(t *testing.T, name string) []byte {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", "megaraid", name))
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func parseMegaRAIDFixtures(t *testing.T, prefix string) []megaraidController {
	t.Helper()
	cs, err := parseMegaRAID(
		readMegaRAIDFixture(t, prefix+"-controller.json"),
		readMegaRAIDFixture(t, prefix+"-drives.json"),
		readMegaRAIDFixture(t, prefix+"-rebuild.json"),
	)
	if err != nil {
		t.Fatal(err)
	}
	return cs
}

func findPD(t *testing.T, c megaraidController, drive string) megaraidPD {
	t.Helper()
	for _, p := range c.pds {
		if p.drive == drive {
			return p
		}
	}
	t.Fatalf("drive %s not found", drive)
	return megaraidPD{}
}

func TestParseMegaRAIDOptimal(t *testing.T) {
	cs := parseMegaRAIDFixtures(t, "optimal")
	if len(cs) != 1 {
		t.Fatalf("controllers: got %d, want 1", len(cs))
	}
	c := cs[0]
	if c.id != "0" || c.model != "Asustek PIKE 3108-8i" || c.serial != "SV00000001" || c.firmware == "N/A" {
		t.Fatalf("controller: %+v", c)
	}

	if len(c.vds) != 1 {
		t.Fatalf("virtual drives: got %d, want 1", len(c.vds))
	}
	v := c.vds[0]
	if v.vd != "0" || v.driveGroup != "0" || v.raidLevel != "RAID5" || v.state != "Optl" {
		t.Fatalf("virtual drive: %+v", v)
	}
	if v.sizeBytes == nil || int64(*v.sizeBytes/(1<<30)) != 16764 { // 16.372 TiB
		t.Fatalf("virtual drive size: %v", v.sizeBytes)
	}

	if len(c.pds) != 4 {
		t.Fatalf("physical drives: got %d, want 4", len(c.pds))
	}
	p := findPD(t, c, "252:0")
	if p.state != "Onln" || p.driveGroup != "0" || p.model != "WDC WD60EZAZ-00ZGHB0" ||
		p.serial != "WD-TEST0000" || p.media != "HDD" || p.intf != "SATA" {
		t.Fatalf("physical drive: %+v", p)
	}
	if p.rebuild != nil {
		t.Fatalf("rebuild progress while idle: %v", *p.rebuild)
	}
	want := map[string]float64{
		"temperature_celsius": 23, "media_errors": 0, "other_errors": 0,
		"predictive_failures": 0, "smart_alert": 0,
	}
	for k, w := range want {
		if got, ok := p.counters[k]; !ok || got != w {
			t.Errorf("%s: got %v (present %v), want %v", k, got, ok, w)
		}
	}
}

func TestParseMegaRAIDDegraded(t *testing.T) {
	c := parseMegaRAIDFixtures(t, "degraded")[0]
	if c.vds[0].state != "Dgrd" {
		t.Fatalf("virtual drive state: %q", c.vds[0].state)
	}
	rb := findPD(t, c, "252:1")
	if rb.state != "Rbld" || rb.rebuild == nil || *rb.rebuild != 42 {
		t.Fatalf("rebuilding drive: state=%q rebuild=%v", rb.state, rb.rebuild)
	}
	bad := findPD(t, c, "252:2")
	if bad.counters["media_errors"] != 3 || bad.counters["predictive_failures"] != 1 || bad.counters["smart_alert"] != 1 {
		t.Fatalf("failing drive counters: %v", bad.counters)
	}
}

func TestParseMegaRAIDNoController(t *testing.T) {
	empty := []byte(`{"Controllers":[]}`)
	cs, err := parseMegaRAID(readMegaRAIDFixture(t, "nocontroller-controller.json"), empty, empty)
	if err != nil {
		t.Fatal(err)
	}
	if len(cs) != 0 {
		t.Fatalf("controllers: got %d, want 0", len(cs))
	}
}

func TestEmitMegaRAIDController(t *testing.T) {
	c := parseMegaRAIDFixtures(t, "degraded")[0]
	ch := make(chan prometheus.Metric, 100)
	emitMegaRAIDController(ch, c)
	close(ch)

	values := map[string][]float64{}
	for m := range ch {
		var pb dto.Metric
		if err := m.Write(&pb); err != nil {
			t.Fatal(err)
		}
		name := descName(m.Desc())
		values[name] = append(values[name], pb.GetGauge().GetValue())
	}

	if got := values["megaraid_virtual_drive_optimal"]; len(got) != 1 || got[0] != 0 {
		t.Errorf("virtual_drive_optimal: %v", got)
	}
	healthy := 0.0
	for _, v := range values["megaraid_physical_drive_healthy"] {
		healthy += v
	}
	if len(values["megaraid_physical_drive_healthy"]) != 4 || healthy != 3 {
		t.Errorf("physical_drive_healthy: %v", values["megaraid_physical_drive_healthy"])
	}
	if got := values["megaraid_physical_drive_rebuild_progress_percent"]; len(got) != 1 || got[0] != 42 {
		t.Errorf("rebuild_progress_percent: %v", got)
	}
	if got := values["megaraid_physical_drive_media_errors"]; len(got) != 4 {
		t.Errorf("media_errors: %v", got)
	}
}

func TestParseStorcliSize(t *testing.T) {
	for in, want := range map[string]float64{
		"5.457 TB":   5.457 * (1 << 40),
		"446.625 GB": 446.625 * (1 << 30),
		"512 B":      512,
	} {
		got := parseStorcliSize(in)
		if got == nil || *got != want {
			t.Errorf("%q: got %v, want %v", in, got, want)
		}
	}
	for _, in := range []string{"", "-", "1.0 XB", "TB"} {
		if got := parseStorcliSize(in); got != nil {
			t.Errorf("%q: got %v, want nil", in, *got)
		}
	}
}

func TestParseStorcliTemperature(t *testing.T) {
	if got := parseStorcliTemperature(" 23C (73.40 F)"); got == nil || *got != 23 {
		t.Errorf("got %v, want 23", got)
	}
	if got := parseStorcliTemperature("N/A"); got != nil {
		t.Errorf("N/A: got %v, want nil", *got)
	}
}

// descName extracts the metric name from a Desc, whose only public view is
// its String(): `Desc{fqName: "name", ...}`.
func descName(d *prometheus.Desc) string {
	s := d.String()
	const p = `fqName: "`
	i := strings.Index(s, p)
	if i < 0 {
		return ""
	}
	s = s[i+len(p):]
	return s[:strings.Index(s, `"`)]
}
