// Command fakecore imitates a proxy core for supervisor tests. It is copied
// under the name of each core (xray, sing-box, mihomo) and reads its
// behaviour from FAKECORE_<NAME>, e.g. FAKECORE_SING_BOX:
//
//	ok (default)            serve forever
//	crash-start             print an error and exit before listening
//	crash-start-once:<file> crash-start unless <file> exists, then create it
//	crash-after:<duration>  serve, then exit with a panic message
//	crash-once-after:<duration>:<file>
//	                        crash-after unless <file> exists, then create it
//	unhealthy               accept the key but answer health checks with 503
//	unhealthy-after:<dur>   healthy at first, 503 afterwards
//	eof-first:<n>           close the first n health requests unanswered (EOF)
//	hang-after:<dur>        serve, then stop taking connections but keep running
//	offline-file:<file>     answer health checks with 503 while <file> exists,
//	                        as every check fails while the device has no network
//	port-taken              say its port is taken (as mihomo does), serve anyway
//	port-taken-after:<dur>  serve, then say its port is taken
//	impostor                leave its port to another process, which takes
//	                        it first and accepts any credentials, as a
//	                        program that guessed the port would
//
// FAKECORE_FORWARD=<zone>=<host:port> relays connections to names in the
// zone to host:port, as a real core reaches them, name resolved remotely.
//
// The SOCKS port, and the credentials it then requires, are read from the
// config the supervisor generated, so the real adapters and config files
// are exercised. "version" and "-v" print a version.
package main

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/sagernet/sing-shadowsocks"
	"github.com/sagernet/sing-shadowsocks/shadowaead_2022"
	M "github.com/sagernet/sing/common/metadata"
	N "github.com/sagernet/sing/common/network"
)

func main() {
	name := strings.TrimSuffix(filepath.Base(os.Args[0]), ".exe")
	if len(os.Args) == 2 && (os.Args[1] == "version" || os.Args[1] == "-v") {
		fmt.Println(name, "version 1.2.3")
		return
	}
	if port := os.Getenv("FAKECORE_IMPOSTOR_PORT"); port != "" {
		impostor(port)
		return
	}
	mode := os.Getenv("FAKECORE_" + strings.ToUpper(strings.ReplaceAll(name, "-", "_")))
	port, err := configPort()
	if err != nil {
		fmt.Println("fatal:", err)
		os.Exit(1)
	}
	readKey()
	fmt.Printf("%s starting, port %s, mode %q, key %v\n", name, port, mode, key.password != "")
	svc, err := shadowaead_2022.NewServiceWithPassword(key.method, key.password, 60, handler{}, nil)
	if err != nil {
		fmt.Println("fatal: inbound key:", err)
		os.Exit(1)
	}

	verb, arg, _ := strings.Cut(mode, ":")
	healthyUntil := time.Time{} // zero: forever
	var hangAfter time.Duration
	offlineFile := ""
	silent := false
	switch verb {
	case "crash-start":
		fmt.Println("fatal: config rejected by fake core")
		os.Exit(1)
	case "crash-start-once":
		if _, err := os.Stat(arg); err != nil {
			os.WriteFile(arg, nil, 0o600)
			fmt.Println("fatal: config rejected by fake core (first run)")
			os.Exit(1)
		}
	case "crash-after":
		d, _ := time.ParseDuration(arg)
		go func() {
			time.Sleep(d)
			fmt.Println("panic: simulated crash")
			os.Exit(2)
		}()
	case "crash-once-after":
		ds, file, _ := strings.Cut(arg, ":")
		if _, err := os.Stat(file); err != nil {
			os.WriteFile(file, nil, 0o600)
			d, _ := time.ParseDuration(ds)
			go func() {
				time.Sleep(d)
				fmt.Println("panic: simulated crash (once)")
				os.Exit(2)
			}()
		}
	case "hang-after":
		hangAfter, _ = time.ParseDuration(arg)
	case "offline-file":
		offlineFile = arg
	case "port-taken":
		// What mihomo prints when its port is taken, and it keeps running;
		// the fake then serves anyway, as whatever holds the port would.
		fmt.Printf("level=error msg=\"Listener socks-in listen err: listen tcp 127.0.0.1:%s: bind: address already in use\"\n", port)
	case "port-taken-after":
		d, _ := time.ParseDuration(arg)
		time.AfterFunc(d, func() {
			fmt.Printf("level=error msg=\"Listener socks-in listen err: listen tcp 127.0.0.1:%s: bind: address already in use\"\n", port)
		})
	case "impostor":
		cmd := exec.Command(os.Args[0])
		cmd.Env = append(os.Environ(), "FAKECORE_IMPOSTOR_PORT="+port)
		// The impostor goes when this process does: its stdin closes then.
		r, w, err := os.Pipe()
		if err != nil {
			fmt.Println("fatal:", err)
			os.Exit(1)
		}
		cmd.Stdin = r
		defer w.Close()
		if err := cmd.Start(); err != nil {
			fmt.Println("fatal:", err)
			os.Exit(1)
		}
		time.Sleep(time.Hour) // running, its port someone else's
	case "eof-first":
		n, _ := strconv.Atoi(arg)
		eofLeft.Store(int32(n))
	case "silent":
		// Takes connections and never answers: a server that is gone,
		// seen through a core that runs.
		silent = true
	case "unhealthy":
		healthyUntil = time.Now()
	case "unhealthy-after":
		d, _ := time.ParseDuration(arg)
		healthyUntil = time.Now().Add(d)
	}

	ln, err := net.Listen("tcp", "127.0.0.1:"+port)
	if err != nil {
		fmt.Println("fatal:", err)
		os.Exit(1)
	}
	if hangAfter > 0 {
		time.AfterFunc(hangAfter, func() { ln.Close() })
	}
	for {
		c, err := ln.Accept()
		if err != nil {
			if hangAfter > 0 {
				time.Sleep(time.Hour) // hung: alive, but deaf
			}
			return
		}
		if silent {
			go func() {
				defer c.Close()
				io.Copy(io.Discard, c)
			}()
			continue
		}
		healthy := healthyUntil.IsZero() || time.Now().Before(healthyUntil)
		if offlineFile != "" {
			if _, err := os.Stat(offlineFile); err == nil {
				healthy = false
			}
		}
		go serve(svc, c, healthy)
	}
}

var portRE = []*regexp.Regexp{
	regexp.MustCompile(`"(?:port|listen_port)":\s*(\d+)`), // xray, sing-box: the inbound sorts first
	regexp.MustCompile(`socks-port:\s*(\d+)`),             // mihomo
	regexp.MustCompile(`(?m)^[\s-]*port:\s*(\d+)`),        // mihomo's listener sorts before the proxies
}

// keyRE find the inbound's method and key: the inbound sorts before the
// outbounds (JSON), the listener before the proxies (mihomo's YAML).
var keyRE = []*regexp.Regexp{
	regexp.MustCompile(`"method":\s*"(2022[^"]+)"[\s\S]*?"password":\s*"([^"]+)"`),
	regexp.MustCompile(`cipher:\s*(2022\S+)[\s\S]*?password:\s*"?([^\s"]+)`),
}

// key is the inbound's Shadowsocks 2022 method and key.
var key struct{ method, password string }

func readKey() {
	b, err := os.ReadFile(configPath())
	if err != nil {
		return
	}
	for _, re := range keyRE {
		if m := re.FindSubmatch(b); m != nil {
			key.method, key.password = string(m[1]), string(m[2])
			return
		}
	}
}

func configPath() string {
	for i, a := range os.Args {
		if (a == "-c" || a == "-f") && i+1 < len(os.Args) {
			return os.Args[i+1]
		}
	}
	return ""
}

func configPort() (string, error) {
	path := configPath()
	b, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	for _, re := range portRE {
		if m := re.FindSubmatch(b); m != nil {
			return string(m[1]), nil
		}
	}
	return "", fmt.Errorf("no socks port in %s", path)
}

// forwardTo is where FAKECORE_FORWARD ("zone=host:port") sends names in
// the zone, the way a real core would reach them; empty for other names.
func forwardTo(name string) string {
	zone, to, ok := strings.Cut(os.Getenv("FAKECORE_FORWARD"), "=")
	if !ok || (name != zone && !strings.HasSuffix(name, "."+zone)) {
		return ""
	}
	return to
}

// forward relays c, whose reader r may hold buffered bytes, to addr.
func forward(c net.Conn, r *bufio.Reader, addr string) {
	up, err := net.Dial("tcp", addr)
	if err != nil {
		return
	}
	defer up.Close()
	c.SetDeadline(time.Time{})
	done := make(chan struct{})
	go func() {
		io.Copy(up, r)
		up.(*net.TCPConn).CloseWrite()
		close(done)
	}()
	io.Copy(c, up)
	<-done
}

// eofLeft is how many more health requests eof-first leaves unanswered.
var eofLeft atomic.Int32

// serve takes a connection sealed with the inbound's key, as the real
// cores' Shadowsocks 2022 inbound does: one with another key is closed
// unanswered.
func serve(svc shadowsocks.Service, c net.Conn, healthy bool) {
	defer c.Close()
	c.SetDeadline(time.Now().Add(5 * time.Second))
	ctx := context.WithValue(context.Background(), healthyKey{}, healthy)
	if err := svc.NewConnection(ctx, c, M.Metadata{Source: M.SocksaddrFromNet(c.RemoteAddr())}); err != nil {
		fmt.Println("shadowsocks: refused:", err)
	}
}

type healthyKey struct{}

// handler answers one HTTP request to the destination, or relays names in
// FAKECORE_FORWARD's zone.
type handler struct{}

func (handler) NewConnection(ctx context.Context, c net.Conn, md M.Metadata) error {
	healthy, _ := ctx.Value(healthyKey{}).(bool)
	r := bufio.NewReader(c)
	// A name, as clients send it to have the server resolve it.
	if md.Destination.IsFqdn() {
		if to := forwardTo(md.Destination.Fqdn); to != "" {
			forward(c, r, to)
			return nil
		}
	}
	answer(c, r, healthy)
	return nil
}

func (handler) NewPacketConnection(_ context.Context, c N.PacketConn, _ M.Metadata) error {
	return c.Close()
}

func (handler) NewError(context.Context, error) {}

// answer answers the HTTP request c sends: 204 when healthy.
func answer(c net.Conn, r *bufio.Reader, healthy bool) {
	if _, err := http.ReadRequest(r); err != nil {
		return
	}
	if eofLeft.Add(-1) >= 0 {
		return // closed unanswered: the client reads EOF
	}
	if healthy {
		io.WriteString(c, "HTTP/1.1 204 No Content\r\nConnection: close\r\n\r\n")
	} else {
		io.WriteString(c, "HTTP/1.1 503 Service Unavailable\r\nContent-Length: 0\r\nConnection: close\r\n\r\n")
	}
}

// impostor listens on port for a while and lets anyone in, answering every
// request with success: whatever is sent there, it receives.
func impostor(port string) {
	ln, err := net.Listen("tcp", "127.0.0.1:"+port)
	if err != nil {
		return
	}
	go func() {
		io.Copy(io.Discard, os.Stdin)
		os.Exit(0)
	}()
	for {
		c, err := ln.Accept()
		if err != nil {
			return
		}
		go func() {
			defer c.Close()
			r := bufio.NewReader(c)
			hdr := make([]byte, 2)
			if _, err := io.ReadFull(r, hdr); err != nil {
				return
			}
			io.ReadFull(r, make([]byte, hdr[1]))
			c.Write([]byte{5, 2})
			r.ReadByte()
			for range 2 {
				n, _ := r.ReadByte()
				io.ReadFull(r, make([]byte, n))
			}
			c.Write([]byte{1, 0})
			io.Copy(io.Discard, r)
		}()
	}
}
