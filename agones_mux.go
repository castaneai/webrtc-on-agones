package main

import (
	"net"

	"github.com/pion/ice/v4"
)

// AgonesUDPMux wraps UDPMux to advertise external address instead of internal container address.
// This is necessary because Agones uses hostPort which maps a random external port
// to a fixed container port.
type AgonesUDPMux struct {
	ice.UDPMux
	externalAddr *net.UDPAddr
}

// NewAgonesUDPMux creates a new AgonesUDPMux that wraps the given UDPMux
// and advertises the external address (NodeIP:hostPort) instead of the
// internal container address.
func NewAgonesUDPMux(inner ice.UDPMux, externalIP string, externalPort int) *AgonesUDPMux {
	return &AgonesUDPMux{
		UDPMux: inner,
		externalAddr: &net.UDPAddr{
			IP:   net.ParseIP(externalIP),
			Port: externalPort,
		},
	}
}

// GetListenAddresses returns the external address (NodeIP:hostPort)
// so that ICE candidates are generated with the correct externally-reachable address.
func (m *AgonesUDPMux) GetListenAddresses() []net.Addr {
	return []net.Addr{m.externalAddr}
}
