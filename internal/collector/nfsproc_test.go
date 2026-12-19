package collector

import (
	"os"
	"testing"
)

func TestCString(t *testing.T) {
	b := make([]int8, 8)
	for i, c := range "READ" {
		b[i] = int8(c)
	}
	if got := cString(b); got != "READ" {
		t.Fatalf("cString = %q, want READ", got)
	}
	full := []int8{'G', 'E', 'T'}
	if got := cString(full); got != "GET" {
		t.Fatalf("cString without NUL = %q, want GET", got)
	}
}

func TestSumTotals(t *testing.T) {
	live := map[nfsUserOp]nfsOpTotals{{1000, "READ"}: {3, 300}}
	exited := map[nfsUserOp]nfsOpTotals{{1000, "READ"}: {2, 200}, {1000, "GETATTR"}: {5, 0}}
	got := sumOpTotals(live, exited)
	if got[nfsUserOp{1000, "READ"}] != (nfsOpTotals{5, 500}) || got[nfsUserOp{1000, "GETATTR"}] != (nfsOpTotals{5, 0}) || len(got) != 2 {
		t.Fatalf("sumOpTotals = %v", got)
	}
	io := sumIOTotals(map[uint32]nfsIOTotals{7: {1, 2}}, map[uint32]nfsIOTotals{7: {10, 20}, 8: {1, 1}})
	if io[7] != (nfsIOTotals{11, 22}) || io[8] != (nfsIOTotals{1, 1}) {
		t.Fatalf("sumIOTotals = %v", io)
	}
}

// TestNFSKernelOffsets resolves the struct offsets against the running
// kernel when it has the sunrpc and nfs module BTF (an NFS client host).
func TestNFSKernelOffsets(t *testing.T) {
	for _, m := range []string{"sunrpc", "nfs"} {
		if _, err := os.Stat("/sys/kernel/btf/" + m); err != nil {
			t.Skipf("no %s module BTF on this kernel", m)
		}
	}
	offs, err := nfsKernelOffsets()
	if err != nil {
		t.Fatal(err)
	}
	if len(offs) != 8 {
		t.Fatalf("got %d offsets, want 8: %v", len(offs), offs)
	}
	// rpc_message.rpc_proc and rpc_program.name are first members.
	if offs["off_message_proc"] != 0 || offs["off_program_name"] != 0 {
		t.Fatalf("unexpected offsets: %v", offs)
	}
	t.Logf("offsets: %v", offs)
}
