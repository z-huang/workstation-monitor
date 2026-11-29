package collector

import (
	"fmt"
	"testing"

	"github.com/prometheus/procfs"
)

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

func TestFilterQuotaMountpointsSkipsAutofsCopies(t *testing.T) {
	always := func(map[string]string) bool { return true }
	cases := []struct {
		name   string
		mounts []*procfs.MountInfo
	}{
		{
			// leibniz: autofs bound the local disk before /data1 was
			// mounted, so the autofs copy has the lower mount ID.
			name: "autofs copy has lower ID",
			mounts: []*procfs.MountInfo{
				{MountID: 48, ParentID: 1, MountPoint: "/", FSType: "ext4", Root: "/", MajorMinorVer: "252:0"},
				{MountID: 538, ParentID: 48, MountPoint: "/nfs/leibniz", FSType: "autofs", Root: "/", MajorMinorVer: "0:63"},
				{MountID: 415, ParentID: 538, MountPoint: "/nfs/leibniz/data1", FSType: "ext4", Root: "/", MajorMinorVer: "8:0"},
				{MountID: 684, ParentID: 48, MountPoint: "/data1", FSType: "ext4", Root: "/", MajorMinorVer: "8:0"},
			},
		},
		{
			// turing: autofs copy is listed first but has the higher ID.
			name: "autofs copy listed first",
			mounts: []*procfs.MountInfo{
				{MountID: 48, ParentID: 1, MountPoint: "/", FSType: "ext4", Root: "/", MajorMinorVer: "252:0"},
				{MountID: 471, ParentID: 48, MountPoint: "/nfs/turing", FSType: "autofs", Root: "/", MajorMinorVer: "0:62"},
				{MountID: 1245, ParentID: 471, MountPoint: "/nfs/turing/data1", FSType: "ext4", Root: "/", MajorMinorVer: "8:0"},
				{MountID: 170, ParentID: 48, MountPoint: "/data1", FSType: "ext4", Root: "/", MajorMinorVer: "8:0"},
			},
		},
	}
	for _, tc := range cases {
		var got []string
		for _, m := range filterQuotaMountpoints(tc.mounts, "ext4", always) {
			got = append(got, m.MountPoint)
		}
		want := []string{"/", "/data1"}
		if fmt.Sprint(got) != fmt.Sprint(want) {
			t.Errorf("%s: got %v, want %v", tc.name, got, want)
		}
	}
}

func TestFilterQuotaMountpointsSkipsBindMounts(t *testing.T) {
	always := func(map[string]string) bool { return true }
	mounts := []*procfs.MountInfo{
		{
			MajorMinorVer: "8:1",
			Root:          "/",
			MountPoint:    "/",
			FSType:        "ext4",
			SuperOptions:  map[string]string{"rw": ""},
		},
		// systemd PrivateTmp: bind of a subdirectory onto /tmp
		{
			MajorMinorVer: "8:1",
			Root:          "/tmp/systemd-private-abc/tmp",
			MountPoint:    "/tmp",
			FSType:        "ext4",
			SuperOptions:  map[string]string{"rw": ""},
		},
		{
			MajorMinorVer: "9:0",
			Root:          "/",
			MountPoint:    "/data1",
			FSType:        "ext4",
			// Feature-based quota: no usrquota in SuperOptions.
			SuperOptions: map[string]string{"rw": "", "stripe": "256"},
		},
		// whole-FS bind of /data1 elsewhere — same device, skip duplicate
		{
			MajorMinorVer: "9:0",
			Root:          "/",
			MountPoint:    "/mnt/data1",
			FSType:        "ext4",
			SuperOptions:  map[string]string{"rw": ""},
		},
		{
			MajorMinorVer: "8:2",
			Root:          "/",
			MountPoint:    "/xfsdata",
			FSType:        "xfs",
			SuperOptions:  map[string]string{"rw": "", "usrquota": ""},
		},
	}

	got := filterQuotaMountpoints(mounts, "ext4", always)
	want := []string{"/", "/data1"}
	if len(got) != len(want) {
		t.Fatalf("got %v, want %v", got, want)
	}
	for i := range want {
		if got[i].MountPoint != want[i] {
			t.Errorf("got[%d]=%q, want %q", i, got[i].MountPoint, want[i])
		}
	}

	gotXFS := filterQuotaMountpoints(mounts, "xfs", xfsUserQuotaSuperOpts)
	if len(gotXFS) != 1 || gotXFS[0].MountPoint != "/xfsdata" {
		t.Errorf("xfs filter: got %v, want [/xfsdata]", gotXFS)
	}
}
