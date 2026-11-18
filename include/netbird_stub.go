//go:build !with_netbird

package include

import (
	"context"

	"github.com/fig0ut/rostra/adapter"
	"github.com/fig0ut/rostra/adapter/endpoint"
	C "github.com/fig0ut/rostra/constant"
	"github.com/fig0ut/rostra/dns"
	"github.com/fig0ut/rostra/log"
	"github.com/fig0ut/rostra/option"

	E "github.com/sagernet/sing/common/exceptions"
)

func registerNetBirdEndpoint(registry *endpoint.Registry) {
	endpoint.Register[option.NetBirdEndpointOptions](registry, C.TypeNetBird, func(ctx context.Context, router adapter.Router, logger log.ContextLogger, tag string, options option.NetBirdEndpointOptions) (adapter.Endpoint, error) {
		return nil, E.New(`NetBird is not included in this build, rebuild with -tags with_netbird`)
	})
}

func registerNetBirdTransport(registry *dns.TransportRegistry) {
	dns.RegisterTransport[option.NetBirdDNSServerOptions](registry, C.DNSTypeNetBird, func(ctx context.Context, logger log.ContextLogger, tag string, options option.NetBirdDNSServerOptions) (adapter.DNSTransport, error) {
		return nil, E.New(`NetBird is not included in this build, rebuild with -tags with_netbird`)
	})
}
