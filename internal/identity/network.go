// SPDX-License-Identifier: GPL-3.0-only

package identity

import (
	"net"
	"os"
	"slices"
	"strings"
)

// maxAddresses keeps the QR code small enough to be scanned easily.
const maxAddresses = 6

// Hosts lists every address a phone can try.
func Hosts() []string {
	hosts := LocalIPs()
	if name, err := os.Hostname(); err == nil && name != "" {
		// Windows answers mDNS for its own name, which survives a change of address.
		hosts = append(hosts, strings.TrimSuffix(name, ".local")+".local")
	}
	return hosts
}

// LocalIPs lists private IPv4 addresses. The one used for internet access comes
// first, because virtual adapters (WSL, VirtualBox, VPN) look the same otherwise.
func LocalIPs() []string {
	var found []string
	add := func(ip net.IP) {
		if ip = ip.To4(); ip != nil && ip.IsPrivate() && !slices.Contains(found, ip.String()) {
			found = append(found, ip.String())
		}
	}
	// Connecting a UDP socket sends nothing; it only asks the system for a route.
	if c, err := net.Dial("udp4", "192.0.2.1:9"); err == nil {
		add(c.LocalAddr().(*net.UDPAddr).IP)
		c.Close()
	}
	interfaces, _ := net.Interfaces()
	for _, i := range interfaces {
		if i.Flags&net.FlagUp == 0 || i.Flags&net.FlagLoopback != 0 {
			continue
		}
		addresses, _ := i.Addrs()
		for _, a := range addresses {
			if n, ok := a.(*net.IPNet); ok {
				add(n.IP)
			}
		}
	}
	return found[:min(len(found), maxAddresses)]
}
