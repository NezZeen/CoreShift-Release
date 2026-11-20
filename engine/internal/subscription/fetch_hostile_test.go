package subscription

import (
	"bytes"
	"compress/gzip"
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"
)

// TestFetchHostileServers: what a panel, or whatever answers in its place,
// can send must end in an error, in bounded time and memory, never in a
// hang or a crash.
func TestFetchHostileServers(t *testing.T) {
	// 1 GiB of zeros, gzipped: about a megabyte on the wire.
	var bomb bytes.Buffer
	zw, _ := gzip.NewWriterLevel(&bomb, gzip.BestCompression)
	zero := make([]byte, 1<<20)
	for range 1024 {
		zw.Write(zero)
	}
	zw.Close()

	mux := http.NewServeMux()
	mux.HandleFunc("/drip", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Length", "100000000")
		for r.Context().Err() == nil {
			w.Write([]byte("A"))
			w.(http.Flusher).Flush()
			time.Sleep(50 * time.Millisecond)
		}
	})
	mux.HandleFunc("/silent", func(w http.ResponseWriter, r *http.Request) {
		<-r.Context().Done()
	})
	mux.HandleFunc("/endless", func(w http.ResponseWriter, r *http.Request) {
		chunk := bytes.Repeat([]byte("QUFB"), 16<<10)
		for r.Context().Err() == nil {
			if _, err := w.Write(chunk); err != nil {
				return
			}
		}
	})
	mux.HandleFunc("/bomb", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Encoding", "gzip")
		w.Header().Set("Content-Length", strconv.Itoa(bomb.Len()))
		w.Write(bomb.Bytes())
	})
	mux.HandleFunc("/cut", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Length", "1000")
		w.Write([]byte("c3M6Ly9"))
		w.(http.Flusher).Flush()
		conn, _, _ := w.(http.Hijacker).Hijack()
		conn.Close()
	})
	mux.HandleFunc("/loop", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/loop", http.StatusFound)
	})
	mux.HandleFunc("/file", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "file:///etc/passwd", http.StatusFound)
	})
	mux.HandleFunc("/garbage", func(w http.ResponseWriter, r *http.Request) {
		for i := range 100 {
			w.Write([]byte{byte(i), 0xff, 0xfe, 0})
		}
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	// The service's clients give the whole fetch 30 s; a second is enough
	// to show that the limit holds.
	client := &http.Client{Timeout: time.Second}
	cases := []struct{ path, want string }{
		{"/drip", "Client.Timeout"},
		{"/silent", "Client.Timeout"},
		{"/endless", "larger than"},
		{"/bomb", "larger than"},
		{"/cut", "EOF"},
		{"/loop", "redirects"},
		{"/file", "unsupported protocol scheme"},
		{"/garbage", "unrecognized"},
	}
	for _, c := range cases {
		t.Run(strings.TrimPrefix(c.path, "/"), func(t *testing.T) {
			var before runtime.MemStats
			runtime.GC()
			runtime.ReadMemStats(&before)
			start := time.Now()
			f, err := Fetch(context.Background(), client, srv.URL+c.path, "")
			took := time.Since(start)
			var after runtime.MemStats
			runtime.ReadMemStats(&after)
			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Errorf("err = %v, want one with %q", err, c.want)
			}
			if len(f.Nodes) != 0 {
				t.Errorf("got %d nodes", len(f.Nodes))
			}
			if strings.Contains(errText(err), srv.URL) {
				t.Errorf("the error names the URL: %v", err)
			}
			if took > 5*time.Second {
				t.Errorf("took %v", took)
			}
			// What was read is bounded by maxBodySize, whatever was sent. The
			// race detector's own bookkeeping counts too: not measured there.
			if grew := after.TotalAlloc - before.TotalAlloc; !raceEnabled && grew > 4*maxBodySize {
				t.Errorf("allocated %d MB", grew>>20)
			}
		})
	}
}

// TestFetchUntrustedCertificate: a panel whose certificate does not check
// out is refused, not read.
func TestFetchUntrustedCertificate(t *testing.T) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte("c3M6Ly8="))
	}))
	defer srv.Close()
	_, err := Fetch(context.Background(), &http.Client{Timeout: 5 * time.Second}, srv.URL, "")
	if err == nil || !strings.Contains(err.Error(), "certificate") {
		t.Fatalf("err = %v, want a certificate error", err)
	}
}

// TestFetchDeadAddress: nothing listening fails at once.
func TestFetchDeadAddress(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := ln.Addr().String()
	ln.Close()
	start := time.Now()
	if _, err := Fetch(context.Background(), &http.Client{Timeout: 5 * time.Second}, "http://"+addr+"/sub", ""); err == nil {
		t.Fatal("no error")
	}
	if took := time.Since(start); took > 2*time.Second {
		t.Errorf("took %v", took)
	}
}

func errText(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}
