package main

import (
	"fmt"
	"net"
	"strings"
)

// resolveListenAddress fills a missing host with a private IPv4 address.
// For example, ":9505" becomes "172.16.131.22:9505". An explicit host
// (including 0.0.0.0 or 127.0.0.1) is left unchanged.
func resolveListenAddress(addr string) (string, error) {
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		return "", fmt.Errorf("invalid listen address %q: %w", addr, err)
	}
	if host != "" {
		return addr, nil
	}
	ip, err := privateIPv4()
	if err != nil {
		return "", err
	}
	return net.JoinHostPort(ip.String(), port), nil
}

// privateIPv4 returns the first usable RFC1918/shared IPv4 address on an
// up, non-loopback, non-virtual interface.
func privateIPv4() (net.IP, error) {
	ifaces, err := net.Interfaces()
	if err != nil {
		return nil, fmt.Errorf("list network interfaces: %w", err)
	}
	for _, iface := range ifaces {
		if iface.Flags&net.FlagUp == 0 || iface.Flags&net.FlagLoopback != 0 {
			continue
		}
		if skipInterface(iface.Name) {
			continue
		}
		addrs, err := iface.Addrs()
		if err != nil {
			continue
		}
		for _, a := range addrs {
			ip := addrIP(a)
			if ip4 := ip.To4(); ip4 != nil && ip4.IsPrivate() {
				return ip4, nil
			}
		}
	}
	return nil, fmt.Errorf("no private IPv4 address found; set --web.listen-address explicitly")
}

func skipInterface(name string) bool {
	name = strings.ToLower(name)
	for _, prefix := range []string{
		"docker", "br-", "veth", "virbr", "cni", "flannel", "weave", "kube-", "lxc", "vnet",
	} {
		if strings.HasPrefix(name, prefix) {
			return true
		}
	}
	return false
}

func addrIP(a net.Addr) net.IP {
	switch v := a.(type) {
	case *net.IPNet:
		return v.IP
	case *net.IPAddr:
		return v.IP
	default:
		return nil
	}
}
