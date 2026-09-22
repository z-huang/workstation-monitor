package collector

import (
	"strings"
	"testing"
)

func TestExt4UserQuotaOpt(t *testing.T) {
	cases := map[string]bool{
		"usrquota":               true,
		"quota":                  true,
		"usrjquota=aquota.user":  true,
		"usrjquota":              true,
		"grpquota":               false,
		"grpjquota=aquota.group": false,
		"jqfmt=vfsv1":            false,
		"rw":                     false,
	}
	for opt, want := range cases {
		if got := ext4UserQuotaOpt(opt); got != want {
			t.Errorf("ext4UserQuotaOpt(%q)=%v, want %v", opt, got, want)
		}
	}
}

func TestParseExt4QuotaCSV(t *testing.T) {
	in := `User,BlockStatus,FileStatus,BlockUsed,BlockSoftLimit,BlockHardLimit,BlockGrace,FileUsed,FileSoftLimit,FileHardLimit,FileGrace
#10088,--,--,498000000,0,0,0,4969000,0,0,0
root,+-,--,1000,500,2000,12345,10,20,30,0
`
	rows, err := parseExt4QuotaCSV(strings.NewReader(in))
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if len(rows) != 2 {
		t.Fatalf("got %d rows, want 2", len(rows))
	}
	if rows[0].id != "10088" {
		t.Errorf("uid: got %q", rows[0].id)
	}
	if rows[0].usedBytes != 498000000*1024 {
		t.Errorf("usedBytes: got %v", rows[0].usedBytes)
	}
	if rows[0].usedInodes != 4969000 {
		t.Errorf("usedInodes: got %v", rows[0].usedInodes)
	}
	if rows[1].id != "root" {
		t.Errorf("second id: got %q", rows[1].id)
	}
	if rows[1].softBytes != 500*1024 || rows[1].hardBytes != 2000*1024 {
		t.Errorf("limits bytes: soft=%v hard=%v", rows[1].softBytes, rows[1].hardBytes)
	}
	if rows[1].softInodes != 20 || rows[1].hardInodes != 30 {
		t.Errorf("limits inodes: soft=%v hard=%v", rows[1].softInodes, rows[1].hardInodes)
	}
}

func TestParseExt4QuotaCSVEmpty(t *testing.T) {
	in := `User,BlockStatus,FileStatus,BlockUsed,BlockSoftLimit,BlockHardLimit,BlockGrace,FileUsed,FileSoftLimit,FileHardLimit,FileGrace
`
	rows, err := parseExt4QuotaCSV(strings.NewReader(in))
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if len(rows) != 0 {
		t.Fatalf("got %d rows, want 0", len(rows))
	}
}
