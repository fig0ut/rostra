//go:build !linux

package libbox

import (
	"os"

	"github.com/fig0ut/rostra/adapter"
)

func (w *platformInterfaceWrapper) CreateAutoRedirect(options adapter.AutoRedirectOptions) (adapter.AutoRedirectSession, error) {
	return nil, os.ErrInvalid
}

func NewAutoRedirectService(options []byte, handler AutoRedirectHandler) (AutoRedirectSession, error) {
	return nil, os.ErrInvalid
}
