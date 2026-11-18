//go:build with_sstp

package include

import (
	"github.com/fig0ut/rostra/adapter/endpoint"
	"github.com/fig0ut/rostra/dns"
	"github.com/fig0ut/rostra/protocol/sstp"
)

func registerSSTPEndpoints(registry *endpoint.Registry) {
	sstp.RegisterEndpoint(registry)
}

func registerSSTPDNSTransport(registry *dns.TransportRegistry) {
	sstp.RegisterDNSTransport(registry)
}
