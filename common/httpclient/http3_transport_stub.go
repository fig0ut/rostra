//go:build !with_quic

package httpclient

import (
	"time"

	"github.com/fig0ut/rostra/common/tls"
	"github.com/fig0ut/rostra/option"

	E "github.com/sagernet/sing/common/exceptions"
	N "github.com/sagernet/sing/common/network"
)

func newHTTP3FallbackTransport(
	rawDialer N.Dialer,
	baseTLSConfig tls.Config,
	h2Fallback *http2Transport,
	options option.QUICOptions,
	fallbackDelay time.Duration,
) (innerTransport, error) {
	return nil, E.New("HTTP/3 requires building with the with_quic tag")
}

func newHTTP3Transport(
	rawDialer N.Dialer,
	baseTLSConfig tls.Config,
	options option.QUICOptions,
) (innerTransport, error) {
	return nil, E.New("HTTP/3 requires building with the with_quic tag")
}
