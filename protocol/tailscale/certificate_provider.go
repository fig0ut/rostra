//go:build with_tailscale

package tailscale

import (
	"context"
	"crypto/tls"
	"time"

	"github.com/fig0ut/rostra/adapter"
	"github.com/fig0ut/rostra/adapter/certificate"
	C "github.com/fig0ut/rostra/constant"
	"github.com/fig0ut/rostra/log"
	"github.com/fig0ut/rostra/option"

	"github.com/sagernet/sing-tailscale"
	E "github.com/sagernet/sing/common/exceptions"
	"github.com/sagernet/sing/service"
)

func RegisterCertificateProvider(registry *certificate.Registry) {
	certificate.Register[option.TailscaleCertificateProviderOptions](registry, C.TypeTailscale, NewCertificateProvider)
}

var (
	_ adapter.CertificateProviderService = (*CertificateProvider)(nil)
	_ adapter.Referrer                   = (*CertificateProvider)(nil)
)

type CertificateProvider struct {
	certificate.Adapter
	endpointTag     string
	endpointManager adapter.EndpointManager
	endpoint        *Endpoint
}

func NewCertificateProvider(ctx context.Context, _ log.ContextLogger, tag string, options option.TailscaleCertificateProviderOptions) (adapter.CertificateProviderService, error) {
	if options.Endpoint == "" {
		return nil, E.New("missing tailscale endpoint tag")
	}
	return &CertificateProvider{
		Adapter:         certificate.NewAdapter(C.TypeTailscale, tag),
		endpointTag:     options.Endpoint,
		endpointManager: service.FromContext[adapter.EndpointManager](ctx),
	}, nil
}

func (p *CertificateProvider) References() ([]string, []string) {
	return []string{p.endpointTag}, nil
}

func (p *CertificateProvider) Start(stage adapter.StartStage, scope *adapter.Scope) error {
	if stage != adapter.StartStateInitialize {
		return nil
	}
	rawEndpoint, loaded := p.endpointManager.Get(p.endpointTag)
	if !loaded {
		return E.New("endpoint not found: ", p.endpointTag)
	}
	endpoint, isTailscale := rawEndpoint.(*Endpoint)
	if !isTailscale {
		return E.New("endpoint is not Tailscale: ", p.endpointTag)
	}
	p.endpoint = endpoint
	return nil
}

func (p *CertificateProvider) GetCertificate(clientHello *tls.ClientHelloInfo) (*tls.Certificate, error) {
	if clientHello.ServerName == "" {
		return nil, E.New("missing SNI server name")
	}
	if !p.endpoint.started.Load() {
		return nil, tailscale.ErrNotReady
	}
	ctx, cancel := context.WithTimeout(clientHello.Context(), time.Minute)
	defer cancel()
	pair, err := p.endpoint.certificates.Get(ctx, clientHello.ServerName, 0)
	if err != nil {
		return nil, err
	}
	return &pair.Certificate, nil
}
