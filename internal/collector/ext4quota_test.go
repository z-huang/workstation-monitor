package collector

import (
	"errors"
	"testing"
	"unsafe"

	"golang.org/x/sys/unix"
)

func TestIfNextDqblkSize(t *testing.T) {
	if got := unsafe.Sizeof(ifNextDqblk{}); got != 72 {
		t.Fatalf("sizeof(if_nextdqblk) = %d, want 72", got)
	}
}

// fakeNextQuota returns a Q_GETNEXTQUOTA stand-in over a sorted id set.
func fakeNextQuota(entries []ifNextDqblk) func(uint32) (ifNextDqblk, error) {
	return func(id uint32) (ifNextDqblk, error) {
		for _, e := range entries {
			if e.ID >= id {
				return e, nil
			}
		}
		return ifNextDqblk{}, unix.ENOENT
	}
}

func TestScanNextQuota(t *testing.T) {
	rows, err := scanNextQuota(fakeNextQuota([]ifNextDqblk{
		{ID: 0, CurSpace: 1 << 20, BSoftLimit: 500, BHardLimit: 2000, CurInodes: 10, ISoftLimit: 20, IHardLimit: 30},
		{ID: 1000}, // no usage, no limits: skipped
		{ID: 10088, CurSpace: 4096, CurInodes: 1},
	}))
	if err != nil {
		t.Fatalf("scan: %v", err)
	}
	if len(rows) != 2 {
		t.Fatalf("got %d rows, want 2: %+v", len(rows), rows)
	}
	r := rows[0]
	if r.id != "0" || r.usedBytes != 1<<20 || r.softBytes != 500*1024 || r.hardBytes != 2000*1024 {
		t.Errorf("row 0 bytes: %+v", r)
	}
	if r.usedInodes != 10 || r.softInodes != 20 || r.hardInodes != 30 {
		t.Errorf("row 0 inodes: %+v", r)
	}
	if rows[1].id != "10088" || rows[1].usedBytes != 4096 {
		t.Errorf("row 1: %+v", rows[1])
	}
}

func TestScanNextQuotaMaxID(t *testing.T) {
	rows, err := scanNextQuota(fakeNextQuota([]ifNextDqblk{{ID: 1<<32 - 1, CurInodes: 1}}))
	if err != nil || len(rows) != 1 {
		t.Fatalf("got %v, %v", rows, err)
	}
}

func TestScanNextQuotaError(t *testing.T) {
	_, err := scanNextQuota(func(uint32) (ifNextDqblk, error) { return ifNextDqblk{}, unix.ESRCH })
	if !errors.Is(err, unix.ESRCH) {
		t.Fatalf("got %v, want ESRCH", err)
	}
}
