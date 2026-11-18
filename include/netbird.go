//go:build with_netbird

package include

import (
	"github.com/fig0ut/rostra/adapter/endpoint"
	"github.com/fig0ut/rostra/dns"
	"github.com/fig0ut/rostra/protocol/netbird"
)

func registerNetBirdEndpoint(registry *endpoint.Registry) {
	netbird.RegisterEndpoint(registry)
}

func registerNetBirdTransport(registry *dns.TransportRegistry) {
	netbird.RegisterTransport(registry)
}
