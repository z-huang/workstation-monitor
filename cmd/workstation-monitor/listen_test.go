package main

import (
	"net"
	"testing"
)

func TestResolveListenAddressKeepsExplicitHost(t *testing.T) {
	for _, addr := range []string{
		"127.0.0.1:9505",
		"0.0.0.0:9505",
		"172.16.131.22:9505",
		"[::1]:9505",
	} {
		got, err := resolveListenAddress(addr)
		if err != nil {
			t.Fatalf("resolveListenAddress(%q): %v", addr, err)
		}
		if got != addr {
			t.Fatalf("resolveListenAddress(%q) = %q, want unchanged", addr, got)
		}
	}
}

func TestResolveListenAddressFillsPrivateHost(t *testing.T) {
	got, err := resolveListenAddress(":19505")
	if err != nil {
		t.Fatalf("resolveListenAddress(:19505): %v", err)
	}
	host, port, err := net.SplitHostPort(got)
	if err != nil {
		t.Fatalf("SplitHostPort(%q): %v", got, err)
	}
	if port != "19505" {
		t.Fatalf("port = %q, want 19505", port)
	}
	ip := net.ParseIP(host)
	if ip == nil || ip.To4() == nil || !ip.IsPrivate() {
		t.Fatalf("host %q is not a private IPv4", host)
	}
}

func TestResolveListenAddressInvalid(t *testing.T) {
	if _, err := resolveListenAddress("not-an-addr"); err == nil {
		t.Fatal("expected error for invalid address")
	}
}

func TestSkipInterface(t *testing.T) {
	cases := map[string]bool{
		"ens4f0":    false,
		"eth0":      false,
		"wlan0":     false,
		"docker0":   true,
		"br-abc123": true,
		"veth0a1b":  true,
		"virbr0":    true,
		"cni0":      true,
	}
	for name, want := range cases {
		if got := skipInterface(name); got != want {
			t.Errorf("skipInterface(%q) = %v, want %v", name, got, want)
		}
	}
}
