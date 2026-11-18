//go:build with_ikev2

package include

import (
	"github.com/fig0ut/rostra/adapter/endpoint"
	"github.com/fig0ut/rostra/dns"
	"github.com/fig0ut/rostra/protocol/ikev2"
)

func registerIKEv2Endpoints(registry *endpoint.Registry) {
	ikev2.RegisterEndpoint(registry)
}

func registerIKEv2DNSTransport(registry *dns.TransportRegistry) {
	ikev2.RegisterDNSTransport(registry)
}
