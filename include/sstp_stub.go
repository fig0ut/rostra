//go:build !with_sstp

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

func registerSSTPEndpoints(registry *endpoint.Registry) {
	endpoint.Register[option.SSTPClientEndpointOptions](registry, C.TypeSSTPClient, func(ctx context.Context, router adapter.Router, logger log.ContextLogger, tag string, options option.SSTPClientEndpointOptions) (adapter.Endpoint, error) {
		return nil, E.New(`SSTP is not included in this build, rebuild with -tags with_sstp`)
	})
	endpoint.Register[option.SSTPServerEndpointOptions](registry, C.TypeSSTPServer, func(ctx context.Context, router adapter.Router, logger log.ContextLogger, tag string, options option.SSTPServerEndpointOptions) (adapter.Endpoint, error) {
		return nil, E.New(`SSTP is not included in this build, rebuild with -tags with_sstp`)
	})
}

func registerSSTPDNSTransport(registry *dns.TransportRegistry) {
	dns.RegisterTransport[option.SSTPDNSServerOptions](registry, C.DNSTypeSSTP, func(ctx context.Context, logger log.ContextLogger, tag string, options option.SSTPDNSServerOptions) (adapter.DNSTransport, error) {
		return nil, E.New(`SSTP is not included in this build, rebuild with -tags with_sstp`)
	})
}
