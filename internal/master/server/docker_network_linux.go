package server

import (
	"errors"
	"fmt"
	"net"
	"os"

	"golang.org/x/sys/unix"
)

func detectDockerNetwork() (DockerNetwork, error) {
	routes, err := os.ReadFile("/proc/net/route")
	if err != nil {
		return DockerNetwork{}, err
	}
	name, gateway := defaultIPv4Route(string(routes))
	if name == "" {
		return DockerNetwork{}, errors.New("no default IPv4 gateway")
	}
	// Require a veth link. A host-network or macvlan container may otherwise
	// inadvertently trust the physical LAN's gateway or entire subnet.
	fd, err := unix.Socket(unix.AF_INET, unix.SOCK_DGRAM|unix.SOCK_CLOEXEC, 0)
	if err != nil {
		return DockerNetwork{}, err
	}
	defer unix.Close(fd)
	info, err := unix.IoctlGetEthtoolDrvinfo(fd, name)
	if err != nil {
		return DockerNetwork{}, err
	}
	if unix.ByteSliceToString(info.Driver[:]) != "veth" {
		return DockerNetwork{}, fmt.Errorf("default interface %s is not a veth device", name)
	}
	iface, err := net.InterfaceByName(name)
	if err != nil {
		return DockerNetwork{}, err
	}
	addrs, err := iface.Addrs()
	if err != nil {
		return DockerNetwork{}, err
	}
	return dockerNetworkForGateway(gateway, addrs)
}
