//go:build linux || darwin || (windows && (amd64 || 386))

package tlsspoof

type rawSpoofer interface {
	Inject(payload []byte) error
	Close() error
}

type rawPrefixWriter struct {
	rawSpoofer
}

func (w rawPrefixWriter) WritePrefix(fake, real []byte) (int, bool, error) {
	return 0, false, w.Inject(fake)
}

func (w rawPrefixWriter) Cancel() {
	if canceler, ok := w.rawSpoofer.(interface{ Cancel() }); ok {
		canceler.Cancel()
	}
}
