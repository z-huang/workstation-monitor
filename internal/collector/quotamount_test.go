package collector

import (
	"fmt"
	"testing"

	"github.com/prometheus/procfs"
)

func TestExt4UserQuotaSuperOpts(t *testing.T) {
	cases := []struct {
		opts map[string]string
		want bool
	}{
		{map[string]string{"usrquota": ""}, true},
		{map[string]string{"quota": ""}, true},
		{map[string]string{"usrjquota": "aquota.user"}, true},
		{map[string]string{"grpquota": ""}, false},
		{map[string]string{"grpjquota": "aquota.group"}, false},
		{map[string]string{"jqfmt": "vfsv1"}, false},
		{map[string]string{"rw": ""}, false},
	}
	for _, tc := range cases {
		if got := ext4UserQuotaSuperOpts(tc.opts); got != tc.want {
			t.Errorf("ext4UserQuotaSuperOpts(%v)=%v, want %v", tc.opts, got, tc.want)
		}
	}
}

func TestXFSUserQuotaSuperOpts(t *testing.T) {
	cases := []struct {
		opts map[string]string
		want bool
	}{
		{map[string]string{"usrquota": ""}, true},
		{map[string]string{"uquota": ""}, true},
		{map[string]string{"uqnoenforce": ""}, true},
		{map[string]string{"gqnoenforce": ""}, false},
		{map[string]string{"rw": ""}, false},
	}
	for _, tc := range cases {
		if got := xfsUserQuotaSuperOpts(tc.opts); got != tc.want {
			t.Errorf("xfsUserQuotaSuperOpts(%v)=%v, want %v", tc.opts, got, tc.want)
		}
	}
}

func TestFilterQuotaMountpointsSkipsBindMounts(t *testing.T) {
	mounts := []*procfs.MountInfo{
		{
			MajorMinorVer: "8:1",
			Root:          "/",
			MountPoint:    "/",
			FSType:        "ext4",
			SuperOptions:  map[string]string{"rw": "", "usrquota": ""},
		},
		// systemd PrivateTmp: bind of a subdirectory onto /tmp
		{
			MajorMinorVer: "8:1",
			Root:          "/tmp/systemd-private-abc/tmp",
			MountPoint:    "/tmp",
			FSType:        "ext4",
			SuperOptions:  map[string]string{"rw": "", "usrquota": ""},
		},
		{
			MajorMinorVer: "9:0",
			Root:          "/",
			MountPoint:    "/data1",
			FSType:        "ext4",
			SuperOptions:  map[string]string{"rw": "", "quota": "", "usrquota": ""},
		},
		// whole-FS bind of /data1 elsewhere — same device, skip duplicate
		{
			MajorMinorVer: "9:0",
			Root:          "/",
			MountPoint:    "/mnt/data1",
			FSType:        "ext4",
			SuperOptions:  map[string]string{"rw": "", "quota": "", "usrquota": ""},
		},
		{
			MajorMinorVer: "8:2",
			Root:          "/",
			MountPoint:    "/xfsdata",
			FSType:        "xfs",
			SuperOptions:  map[string]string{"rw": "", "usrquota": ""},
		},
	}

	got := filterQuotaMountpoints(mounts, "ext4", ext4UserQuotaSuperOpts)
	want := []string{"/", "/data1"}
	if len(got) != len(want) {
		t.Fatalf("got %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("got[%d]=%q, want %q", i, got[i], want[i])
		}
	}
}

func TestQuotaNotEnabled(t *testing.T) {
	err := fmt.Errorf("repquota /tmp: exit status 1: repquota: Mountpoint (or device) /tmp not found or has no quota enabled.")
	if !quotaNotEnabled(err) {
		t.Fatal("expected quotaNotEnabled")
	}
	if quotaNotEnabled(fmt.Errorf("permission denied")) {
		t.Fatal("did not expect quotaNotEnabled")
	}
	if quotaNotEnabled(nil) {
		t.Fatal("nil should not match")
	}
}
