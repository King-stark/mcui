package server

import (
	"encoding/binary"
	"errors"
	"log/slog"
	"net"
	"net/netip"
	"os"
	"strconv"
	"strings"
)

// DockerNetwork describes the bridge on the container's default route.
// A nil network means Docker support is off. An empty network adds no trust.
type DockerNetwork struct {
	gateway netip.Addr
	subnet  netip.Prefix
}

func DockerNetworkFromEnv() *DockerNetwork {
	if !strings.EqualFold(strings.TrimSpace(os.Getenv("DOCKER_CONTAINER")), "true") {
		return nil
	}
	network, err := detectDockerNetwork()
	if err != nil {
		slog.Warn("Docker proxy network unavailable, using only configured trusted proxies", "err", err)
	}
	return &network
}

func dockerNetworkForGateway(gateway netip.Addr, addrs []net.Addr) (DockerNetwork, error) {
	for _, addr := range addrs {
		prefix, err := netip.ParsePrefix(addr.String())
		if err == nil && prefix.Bits() > 0 && prefix.Contains(gateway) {
			return DockerNetwork{gateway: gateway, subnet: prefix.Masked()}, nil
		}
	}
	return DockerNetwork{}, errors.New("default gateway is outside the interface subnets")
}

// Linux exposes IPv4 routes as native-endian hex words. Select only the
// lowest-metric active default route, even on multi-network containers.
func defaultIPv4Route(routes string) (string, netip.Addr) {
	var name string
	var gateway netip.Addr
	var bestMetric uint64
	for line := range strings.Lines(routes) {
		fields := strings.Fields(line)
		if len(fields) < 8 || fields[1] != "00000000" || fields[7] != "00000000" {
			continue
		}
		flags, err := strconv.ParseUint(fields[3], 16, 16)
		const upGateway = 0x1 | 0x2 // RTF_UP | RTF_GATEWAY
		if err != nil || flags&upGateway != upGateway {
			continue
		}
		metric, err := strconv.ParseUint(fields[6], 10, 32)
		if err != nil || (name != "" && metric >= bestMetric) {
			continue
		}
		raw, err := strconv.ParseUint(fields[2], 16, 32)
		if err != nil || raw == 0 {
			continue
		}
		var ip [4]byte
		binary.NativeEndian.PutUint32(ip[:], uint32(raw))
		name, gateway, bestMetric = fields[0], netip.AddrFrom4(ip), metric
	}
	return name, gateway
}
