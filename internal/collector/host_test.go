package collector

import (
	"testing"

	"github.com/shirou/gopsutil/v4/cpu"
)

func TestCPUModelNameX86(t *testing.T) {
	infos := []cpu.InfoStat{
		{VendorID: "AuthenticAMD", ModelName: "AMD Ryzen 9 7950X 16-Core Processor"},
		{VendorID: "AuthenticAMD", ModelName: "AMD Ryzen 9 7950X 16-Core Processor"},
	}
	if got, want := cpuModelName(infos), "AMD Ryzen 9 7950X 16-Core Processor"; got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}

// spark (DGX Spark, NVIDIA GB10): 10 Cortex-X925 and 10 Cortex-A725, core 0 is an A725.
func TestCPUModelNameGB10(t *testing.T) {
	var infos []cpu.InfoStat
	for _, part := range []string{"Cortex-A725", "Cortex-A725", "Cortex-X925", "Cortex-X925"} {
		infos = append(infos, cpu.InfoStat{VendorID: "ARM", ModelName: part})
	}
	if got, want := cpuModelName(infos), "Cortex-A725 + Cortex-X925"; got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}

func TestCPUModelNameUnknownPart(t *testing.T) {
	infos := []cpu.InfoStat{{VendorID: "ARM", Model: "0xfff", ModelName: "Undefined"}}
	if got, want := cpuModelName(infos), "ARM 0xfff"; got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}
