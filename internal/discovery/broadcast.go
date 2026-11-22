package discovery

import (
	"net"
	"strconv"
)

type ifaceInfo struct {
	Flags net.Flags
	Addrs []net.Addr
}

func broadcastTargets(port int, override string, ifaces []ifaceInfo) []string {
	if override != "" {
		return []string{override}
	}

	limited := net.JoinHostPort("255.255.255.255", strconv.Itoa(port))
	loopback := net.JoinHostPort("127.255.255.255", strconv.Itoa(port))
	targets := []string{limited, loopback}
	seen := map[string]bool{limited: true, loopback: true}

	for _, iface := range ifaces {
		if iface.Flags&net.FlagUp == 0 ||
			iface.Flags&net.FlagBroadcast == 0 ||
			iface.Flags&net.FlagLoopback != 0 {
			continue
		}
		for _, addr := range iface.Addrs {
			ipnet, ok := addr.(*net.IPNet)
			if !ok {
				continue
			}
			ip := ipnet.IP.To4()
			if ip == nil {
				continue
			}
			mask := ipnet.Mask
			if len(mask) == net.IPv6len {
				mask = mask[12:]
			}
			if len(mask) != net.IPv4len {
				continue
			}

			bcast := make(net.IP, net.IPv4len)
			for i := range bcast {
				bcast[i] = ip[i] | ^mask[i]
			}
			target := net.JoinHostPort(bcast.String(), strconv.Itoa(port))
			if seen[target] {
				continue
			}
			seen[target] = true
			targets = append(targets, target)
		}
	}
	return targets
}

func systemInterfaces() []ifaceInfo {
	ifaces, err := net.Interfaces()
	if err != nil {
		return nil
	}
	out := make([]ifaceInfo, 0, len(ifaces))
	for _, iface := range ifaces {
		addrs, err := iface.Addrs()
		if err != nil {
			continue
		}
		out = append(out, ifaceInfo{Flags: iface.Flags, Addrs: addrs})
	}
	return out
}
