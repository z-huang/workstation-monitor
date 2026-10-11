package collector

import "testing"

func TestParseAptSimulation(t *testing.T) {
	out := []byte(`Reading package lists...
Building dependency tree...
Calculating upgrade...
The following packages will be upgraded:
  base-files libssl3t64
Inst base-files [13ubuntu10.4] (13ubuntu10.5 Ubuntu:24.04/noble-updates [amd64])
Inst libssl3t64 [3.0.13-0ubuntu3.5] (3.0.13-0ubuntu3.6 Ubuntu:24.04/noble-updates, Ubuntu:24.04/noble-security [amd64])
Inst linux-image-6.8.0-150-generic (6.8.0-150.150 Ubuntu:24.04/noble-security [amd64])
Conf base-files (13ubuntu10.5 Ubuntu:24.04/noble-updates [amd64])
Conf libssl3t64 (3.0.13-0ubuntu3.6 Ubuntu:24.04/noble-updates, Ubuntu:24.04/noble-security [amd64])
`)
	got := parseAptSimulation(out)
	if got.total != 3 || got.security != 2 {
		t.Fatalf("got total=%d security=%d, want 3 and 2", got.total, got.security)
	}
}

func TestParseAptSimulationNothingToDo(t *testing.T) {
	out := []byte("Reading package lists...\n0 upgraded, 0 newly installed, 0 to remove and 0 not upgraded.\n")
	if got := parseAptSimulation(out); got != (aptUpgrades{}) {
		t.Fatalf("got %+v, want zero", got)
	}
}
