package collector

import (
	"testing"

	"github.com/shirou/gopsutil/v3/process"
)

func TestParseProcKBField(t *testing.T) {
	smapsRollup := `55a1b8e00000-7fffcdfff000 ---p 00000000 00:00 0                          [rollup]
Rss:               12345 kB
Pss:                6789 kB
Pss_Anon:           4000 kB
Pss_File:           2789 kB
Pss_Shmem:             0 kB
Shared_Clean:       1000 kB
Private_Dirty:      5000 kB
Swap:                100 kB
SwapPss:              50 kB
`
	if got := parseProcKBField(smapsRollup, "Pss:"); got != 6789*1024 {
		t.Errorf("Pss: got %d, want %d", got, 6789*1024)
	}
	// "Pss:" must not match "Pss_Anon:" / "Pss_File:" / etc.
	if got := parseProcKBField(smapsRollup, "Pss_Anon:"); got != 4000*1024 {
		t.Errorf("Pss_Anon: got %d, want %d", got, 4000*1024)
	}

	status := `Name:	bash
VmRSS:	  2048 kB
VmSwap:	   512 kB
`
	if got := parseProcKBField(status, "VmSwap:"); got != 512*1024 {
		t.Errorf("VmSwap: got %d, want %d", got, 512*1024)
	}
	if got := parseProcKBField(status, "Pss:"); got != 0 {
		t.Errorf("missing field: got %d, want 0", got)
	}
	if got := parseProcKBField("Pss: not-a-number kB\n", "Pss:"); got != 0 {
		t.Errorf("bad value: got %d, want 0", got)
	}
}

func TestParseProcStatus(t *testing.T) {
	user := "Name:\tpython\nUid:\t1001\t1001\t1001\t1001\nKthread:\t0\nVmSize:\t 1000 kB\nVmRSS:\t   300 kB\nVmSwap:\t   512 kB\nThreads:\t12\n"
	got := parseProcStatus(user)
	want := procStatus{uid: "1001", rss: 300 * 1024, swap: 512 * 1024, threads: 12}
	if got != want {
		t.Errorf("user process: got %+v, want %+v", got, want)
	}

	kthread := "Name:\tkthreadd\nUid:\t0\t0\t0\t0\nKthread:\t1\nThreads:\t1\n"
	got = parseProcStatus(kthread)
	want = procStatus{uid: "0", threads: 1, kernelThread: true}
	if got != want {
		t.Errorf("kernel thread: got %+v, want %+v", got, want)
	}
}

func TestInstantCPUPercentMemo(t *testing.T) {
	resetInstantCPUMemo()
	instantCPUMemo.Lock()
	instantCPUMemo.byPID[12345] = 42.5
	instantCPUMemo.Unlock()

	// Memo hit must not call Percent (pid need not exist).
	got, err := instantCPUPercent(&process.Process{Pid: 12345})
	if err != nil {
		t.Fatalf("instantCPUPercent: %v", err)
	}
	if got != 42.5 {
		t.Fatalf("memo hit: got %v, want 42.5", got)
	}

	resetInstantCPUMemo()
	instantCPUMemo.Lock()
	_, ok := instantCPUMemo.byPID[12345]
	instantCPUMemo.Unlock()
	if ok {
		t.Fatal("resetInstantCPUMemo did not clear memo")
	}
}
