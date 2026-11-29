package main

import (
	"io"
	"os"
	"runtime/debug"
	"sync"

	"coreshift/engine/internal/redact"
)

// The service's log, coreshiftd.log in the data directory, is rotated when
// it reaches logMaxSize, not only when the service starts: on Linux the
// service runs from boot for weeks. logKeep old copies stay next to it.
const (
	logMaxSize = 5 << 20
	logKeep    = 3
)

// logFile is the service's log on disk. It moves on to a new file at max
// bytes (rotateLog), and a crash of the service (an unrecovered panic, a
// fatal error of the runtime) is written to it too: without that it went
// to a stderr the Windows service has nowhere and Linux keeps only in the
// system's journal.
type logFile struct {
	mu   sync.Mutex
	path string
	keep int
	max  int64
	f    *os.File
	size int64
	// closed is set by Close; a file that could not be opened at a
	// rotation (a full disk) is tried again at the next line instead.
	closed bool
}

// openLogFile rotates the log of the previous run (rotateLog) and starts a
// new one at path.
func openLogFile(path string, keep int, max int64) (*logFile, error) {
	rotateLog(path, keep)
	l := &logFile{path: path, keep: keep, max: max}
	if err := l.open(); err != nil {
		return nil, err
	}
	return l, nil
}

func (l *logFile) open() error {
	f, err := os.OpenFile(l.path, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return err
	}
	l.f, l.size = f, 0
	// The runtime keeps its own copy of the descriptor.
	debug.SetCrashOutput(f, debug.CrashOptions{})
	return nil
}

func (l *logFile) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.closed {
		return 0, os.ErrClosed
	}
	if l.f == nil {
		if err := l.open(); err != nil {
			return 0, err
		}
	}
	if l.size > 0 && l.size+int64(len(p)) > l.max {
		// The runtime's copy of the descriptor goes too: on Windows an open
		// file cannot be renamed.
		debug.SetCrashOutput(nil, debug.CrashOptions{})
		l.f.Close()
		rotateLog(l.path, l.keep)
		if err := l.open(); err != nil {
			l.f = nil
			return 0, err
		}
	}
	n, err := l.f.Write(p)
	l.size += int64(n)
	return n, err
}

func (l *logFile) Close() error {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.closed = true
	if l.f == nil {
		return nil
	}
	debug.SetCrashOutput(nil, debug.CrashOptions{})
	err := l.f.Close()
	l.f = nil
	return err
}

// redactWriter writes what it is given without the secrets in it
// (redact.String): the service's own lines (an error of the API, of an
// auto-connect) and the standard logger's carry a link now and then. The
// events are redacted before they get here; another pass changes nothing.
type redactWriter struct{ w io.Writer }

func (r redactWriter) Write(p []byte) (int, error) {
	if _, err := io.WriteString(r.w, redact.String(string(p))); err != nil {
		return 0, err
	}
	return len(p), nil
}
