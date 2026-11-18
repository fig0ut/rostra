//go:build !with_ikev2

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

func registerIKEv2Endpoints(registry *endpoint.Registry) {
	endpoint.Register[option.IKEv2ClientEndpointOptions](registry, C.TypeIKEv2Client, func(ctx context.Context, router adapter.Router, logger log.ContextLogger, tag string, options option.IKEv2ClientEndpointOptions) (adapter.Endpoint, error) {
		return nil, E.New(`IKEv2 is not included in this build, rebuild with -tags with_ikev2`)
	})
	endpoint.Register[option.IKEv2ServerEndpointOptions](registry, C.TypeIKEv2Server, func(ctx context.Context, router adapter.Router, logger log.ContextLogger, tag string, options option.IKEv2ServerEndpointOptions) (adapter.Endpoint, error) {
		return nil, E.New(`IKEv2 is not included in this build, rebuild with -tags with_ikev2`)
	})
}

func registerIKEv2DNSTransport(registry *dns.TransportRegistry) {
	dns.RegisterTransport[option.IKEv2DNSServerOptions](registry, C.DNSTypeIKEv2, func(ctx context.Context, logger log.ContextLogger, tag string, options option.IKEv2DNSServerOptions) (adapter.DNSTransport, error) {
		return nil, E.New(`IKEv2 is not included in this build, rebuild with -tags with_ikev2`)
	})
}
