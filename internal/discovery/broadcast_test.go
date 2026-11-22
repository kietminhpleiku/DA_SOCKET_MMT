//go:build discovery_broadcast

package discovery

import (
	"net"
	"slices"
	"testing"
)

// ifaceInfoWith builds the interface description that broadcastTargets
// consumes. The CIDR host address is kept (not the network address) because
// directed broadcast math needs the host bits.
func ifaceInfoWith(flags net.Flags, cidrs ...string) ifaceInfo {
	addrs := make([]net.Addr, 0, len(cidrs))
	for _, cidr := range cidrs {
		ip, network, err := net.ParseCIDR(cidr)
		if err != nil {
			panic(err)
		}
		addrs = append(addrs, &net.IPNet{IP: ip, Mask: network.Mask})
	}
	return ifaceInfo{Flags: flags, Addrs: addrs}
}

func TestBroadcastTargetsAlwaysIncludesLimitedAndLoopback(t *testing.T) {
	got := broadcastTargets(9999, "", nil)
	want := []string{
		"255.255.255.255:9999",
		"127.255.255.255:9999",
	}
	if !slices.Equal(got, want) {
		t.Fatalf("broadcastTargets() = %v, want %v", got, want)
	}
}

func TestBroadcastTargetsDirected(t *testing.T) {
	tests := []struct {
		name string
		cidr string
		want string
	}{
		{"slash 24", "192.168.100.91/24", "192.168.100.255:9999"},
		{"slash 16", "192.168.100.91/16", "192.168.255.255:9999"},
		{"slash 20", "172.16.5.7/20", "172.16.15.255:9999"},
		{"slash 8", "10.0.0.5/8", "10.255.255.255:9999"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ifaces := []ifaceInfo{ifaceInfoWith(net.FlagUp|net.FlagBroadcast, tt.cidr)}
			want := []string{
				"255.255.255.255:9999",
				"127.255.255.255:9999",
				tt.want,
			}
			if got := broadcastTargets(9999, "", ifaces); !slices.Equal(got, want) {
				t.Fatalf("broadcastTargets() = %v, want %v", got, want)
			}
		})
	}
}

func TestBroadcastTargetsSkipsInterfacesWithoutUsableBroadcast(t *testing.T) {
	ifaces := []ifaceInfo{
		ifaceInfoWith(net.FlagUp|net.FlagLoopback|net.FlagBroadcast, "127.0.0.1/8"),
		ifaceInfoWith(net.FlagUp|net.FlagPointToPoint, "10.8.0.2/24"),
		ifaceInfoWith(net.FlagBroadcast, "192.168.1.5/24"), // down: no FlagUp
		ifaceInfoWith(net.FlagUp|net.FlagBroadcast, "fe80::1/64"),
	}

	want := []string{
		"255.255.255.255:9999",
		"127.255.255.255:9999",
	}
	if got := broadcastTargets(9999, "", ifaces); !slices.Equal(got, want) {
		t.Fatalf("broadcastTargets() = %v, want %v", got, want)
	}
}

func TestBroadcastTargetsDedupesDirectedAddresses(t *testing.T) {
	ifaces := []ifaceInfo{
		ifaceInfoWith(net.FlagUp|net.FlagBroadcast, "192.168.1.5/24"),
		ifaceInfoWith(net.FlagUp|net.FlagBroadcast, "192.168.1.6/24"),
	}

	got := broadcastTargets(9999, "", ifaces)
	count := 0
	for _, target := range got {
		if target == "192.168.1.255:9999" {
			count++
		}
	}
	if count != 1 {
		t.Fatalf("directed target appears %d times in %v, want once", count, got)
	}
}

func TestBroadcastTargetsOverrideReplacesEverything(t *testing.T) {
	ifaces := []ifaceInfo{
		ifaceInfoWith(net.FlagUp|net.FlagBroadcast, "192.168.1.5/24"),
	}

	want := []string{"10.1.2.3:9999"}
	if got := broadcastTargets(9999, "10.1.2.3:9999", ifaces); !slices.Equal(got, want) {
		t.Fatalf("broadcastTargets(override) = %v, want %v", got, want)
	}
}

func TestBroadcastTargetsKeepsInterfaceOrder(t *testing.T) {
	ifaces := []ifaceInfo{
		ifaceInfoWith(net.FlagUp|net.FlagBroadcast, "10.0.0.5/8"),
		ifaceInfoWith(net.FlagUp|net.FlagBroadcast, "192.168.1.5/24"),
	}

	want := []string{
		"255.255.255.255:9999",
		"127.255.255.255:9999",
		"10.255.255.255:9999",
		"192.168.1.255:9999",
	}
	if got := broadcastTargets(9999, "", ifaces); !slices.Equal(got, want) {
		t.Fatalf("broadcastTargets() = %v, want %v", got, want)
	}
}

func TestBroadcastTargetsIgnoresIPv6OnMixedInterface(t *testing.T) {
	ifaces := []ifaceInfo{
		ifaceInfoWith(net.FlagUp|net.FlagBroadcast, "fe80::1/64", "192.168.1.5/24"),
	}

	want := []string{
		"255.255.255.255:9999",
		"127.255.255.255:9999",
		"192.168.1.255:9999",
	}
	if got := broadcastTargets(9999, "", ifaces); !slices.Equal(got, want) {
		t.Fatalf("broadcastTargets() = %v, want %v", got, want)
	}
}
