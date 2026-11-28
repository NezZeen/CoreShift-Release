// Package socksgate holds the SOCKS5 port that the TUN layer, and without
// it the user's programs, send traffic to, for as long as a connection
// lasts, in front of whichever core runs.
//
// Each core listens on a loopback port of its own, a new one on every
// start, and requires credentials only the engine knows. The gate checks
// the client's credentials (or lets it in, as the open proxy without the
// TUN layer), connects to the current core, authenticates there, passes
// the client's request on and the core's reply back, and from then on
// relays the bytes unchanged. Every SOCKS command therefore works the way
// the core implements it. UDP ASSOCIATE gets a UDP relay of the gate's
// own, in front of the core's, so that datagrams too pass the gate.
//
// Everything the user's traffic sends and receives through the node thus
// passes the gate, which counts it (Traffic): the cores need no API of
// their own for that, one more port another program on the device could
// read.
//
// Swapping cores never closes the gate's port: no other program can take
// it in between, as it could when each core opened the port itself.
package socksgate

import (
	"context"
	"crypto/subtle"
	"errors"
	"io"
	"log"
	"net"
	"net/netip"
	"sync"
	"sync/atomic"
	"time"

	"coreshift/engine/internal/core"

	"github.com/sagernet/sing-shadowsocks/shadowaead_2022"
	M "github.com/sagernet/sing/common/metadata"
)

// Target is the core connections are relayed to: its inbound, Shadowsocks
// 2022 with its key (core.Key), TCP and UDP.
type Target = core.Inbound

type Config struct {
	// Listen is the gate's port.
	Listen netip.AddrPort
	// Auth is what a client must give, unless Open. Without credentials
	// the gate is open.
	Auth core.SOCKSAuth
	// Open lets in clients without credentials: the proxy the user's
	// programs are set to use has none to give (browsers cannot).
	Open bool
	// Wait is how long a connection that comes while no core runs, during
	// a swap, waits for the next one; zero means DefaultWait.
	Wait time.Duration
	// Guest are other credentials the gate takes besides Auth: those the
	// user's apps are given (Android's proxy without the VPN, where any
	// app on the phone could reach an open port).
	Guest core.SOCKSAuth
	// HTTP serves HTTP proxy requests on the same port too (http.go): what
	// the system proxy of Windows and most programs speak. They need
	// Auth or Guest as Basic proxy credentials, unless the gate is Open
	// or OpenHTTP.
	HTTP bool
	// OpenHTTP lets HTTP requests in without credentials while SOCKS still
	// needs them: Android's Wi-Fi proxy setting has no field for them.
	OpenHTTP bool
	// MaxSessions caps the client connections open at once; the excess is
	// closed on arrival. Zero means DefaultMaxSessions for an open or
	// guest-accepting gate and no cap for one only its own credentials open.
	MaxSessions int
	// Key, when set, makes the port take Shadowsocks 2022 with it (UDP over
	// TCP too) instead of SOCKS and HTTP (keyed.go): the gate behind the TUN
	// layer, which no other program is to use or find.
	Key core.Key
}

// DefaultMaxSessions is the cap on concurrent client connections: the port
// of the open proxy (without the TUN layer) takes connections from any
// program, and without a limit one could exhaust the engine's descriptors
// and memory. Real use is far below it.
const DefaultMaxSessions = 512

// DefaultWait covers a core starting (a few seconds at most): what
// connects in the meantime goes to the new core rather than failing.
const DefaultWait = 10 * time.Second

// handshakeTimeout bounds the SOCKS greeting on either side, and
// replyTimeout the core's answer to a request, which may come only once
// the core has reached the destination through the server.
const (
	handshakeTimeout = 10 * time.Second
	replyTimeout     = time.Minute
)

// Gate is a listening gate. Its methods are safe for concurrent use.
type Gate struct {
	ln   net.Listener
	auth core.SOCKSAuth
	open bool
	wait time.Duration
	// guest, http and openHTTP are Config's Guest, HTTP and OpenHTTP.
	guest          core.SOCKSAuth
	http, openHTTP bool
	// keyed is the Shadowsocks side of a gate with Config.Key.
	keyed *keyed

	// up and down count the bytes clients sent through the cores and got
	// back, TCP and UDP payload alike.
	up, down atomic.Int64

	mu      sync.Mutex
	target  Target
	gen     uint64        // bumped by every SetTarget
	changed chan struct{} // closed, and replaced, when the target changes
	closed  bool
	conns   map[*session]struct{}
	wg      sync.WaitGroup

	// maxSessions (0: none) caps active, the sessions whose goroutines run (conns
	// shrinks sooner, when a target change closes sessions). turnedAway is
	// when the last refusal was logged: once a minute is enough.
	maxSessions int
	active      int
	turnedAway  time.Time
}

// session is one client connection and, once relayed, its connection to
// the core and, for UDP ASSOCIATE, the gate's UDP relay.
type session struct {
	client, core net.Conn
	udp          net.PacketConn
	gen          uint64 // the target core was dialled for
	// target is the core dialled, whose key seals what goes there.
	target Target
}

func (s *session) close() {
	s.client.Close()
	if s.core != nil {
		s.core.Close()
	}
	if s.udp != nil {
		s.udp.Close()
	}
}

// Listen opens the gate on cfg.Listen. It relays nothing until SetTarget.
func Listen(cfg Config) (*Gate, error) {
	lc := net.ListenConfig{Control: exclusive}
	ln, err := lc.Listen(context.Background(), "tcp", cfg.Listen.String())
	if err != nil {
		return nil, err
	}
	g := &Gate{
		ln: ln, auth: cfg.Auth, open: cfg.Open || !cfg.Auth.Set(), wait: cfg.Wait,
		guest: cfg.Guest, http: cfg.HTTP, openHTTP: cfg.OpenHTTP,
		changed: make(chan struct{}), conns: map[*session]struct{}{},
	}
	if g.wait <= 0 {
		g.wait = DefaultWait
	}
	// Behind the TUN layer the gate carries every connection of the device,
	// thousands at times, and only the layer holds its credentials: no cap
	// there. The cap is for the port that others can reach (see
	// DefaultMaxSessions).
	g.maxSessions = cfg.MaxSessions
	if cfg.Key.Set() {
		if err := g.listenKeyed(cfg.Key); err != nil {
			ln.Close()
			return nil, err
		}
	} else if g.maxSessions <= 0 && (g.open || g.guest.Set() || g.openHTTP) {
		g.maxSessions = DefaultMaxSessions
	}
	g.wg.Add(1)
	go g.serve()
	return g, nil
}

// Addr is where the gate listens.
func (g *Gate) Addr() netip.AddrPort {
	return netip.MustParseAddrPort(g.ln.Addr().String())
}

// Traffic is what clients have sent (Up) through the cores and received
// (Down) since the gate opened, in bytes: the payload of TCP connections
// and UDP datagrams, without SOCKS's own messages and headers.
func (g *Gate) Traffic() core.Traffic {
	return core.Traffic{Up: g.up.Load(), Down: g.down.Load()}
}

// SetTarget makes t the core new connections go to; the zero Target
// stops relaying until the next one. Connections to the previous core are
// closed: it is being stopped, and a client is better told at once.
func (g *Gate) SetTarget(t Target) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.closed {
		return
	}
	g.target = t
	g.gen++
	close(g.changed)
	g.changed = make(chan struct{})
	for s := range g.conns {
		if s.core != nil {
			s.close()
			delete(g.conns, s)
		}
	}
	if g.keyed != nil {
		g.keyed.closeSessions()
	}
}

// Sessions is the number of client connections open, relayed or not.
func (g *Gate) Sessions() int {
	g.mu.Lock()
	defer g.mu.Unlock()
	return len(g.conns)
}

// Close stops listening and closes every connection.
func (g *Gate) Close() error {
	g.mu.Lock()
	if g.closed {
		g.mu.Unlock()
		return nil
	}
	g.closed = true
	close(g.changed)
	for s := range g.conns {
		s.close()
	}
	clear(g.conns)
	g.mu.Unlock()
	if g.keyed != nil {
		g.keyed.closeSessions()
	}
	err := g.ln.Close()
	g.wg.Wait()
	return err
}

func (g *Gate) serve() {
	defer g.wg.Done()
	var backoff time.Duration
	for {
		c, err := g.ln.Accept()
		if err != nil {
			if errors.Is(err, net.ErrClosed) {
				return
			}
			// Out of file descriptors and the like: the port stays ours
			// while it passes.
			backoff = min(max(2*backoff, 5*time.Millisecond), time.Second)
			time.Sleep(backoff)
			continue
		}
		backoff = 0
		// Buffered, so the first byte tells SOCKS from HTTP (http.go).
		s := &session{client: newBufConn(c)}
		g.mu.Lock()
		if g.closed {
			g.mu.Unlock()
			c.Close()
			return
		}
		if g.maxSessions > 0 && g.active >= g.maxSessions {
			warn := time.Since(g.turnedAway) >= time.Minute
			if warn {
				g.turnedAway = time.Now()
			}
			g.mu.Unlock()
			c.Close()
			if warn {
				log.Printf("socksgate: %d connections open, more are turned away", g.maxSessions)
			}
			continue
		}
		g.active++
		g.conns[s] = struct{}{}
		g.wg.Add(1)
		g.mu.Unlock()
		go func() {
			defer g.wg.Done()
			if g.keyed != nil {
				g.handleKeyed(s)
			} else {
				g.handle(s)
			}
			g.mu.Lock()
			delete(g.conns, s)
			g.active--
			g.mu.Unlock()
			s.close()
		}()
	}
}

func (g *Gate) handle(s *session) {
	c := s.client
	c.SetDeadline(time.Now().Add(handshakeTimeout))
	// The connection to the core is made while the client greets: the
	// two handshakes overlap instead of adding up.
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	type dialed struct {
		up  net.Conn
		err error
	}
	ch := make(chan dialed, 1)
	go func() {
		up, err := g.dialCore(ctx, s)
		ch <- dialed{up, err}
	}()
	if first, err := s.client.(*bufConn).r.Peek(1); err == nil && first[0] != 5 && g.http {
		used := false
		g.serveHTTP(s, func() (net.Conn, error) {
			used = true
			d := <-ch
			return d.up, d.err
		})
		if !used {
			cancel()
			if d := <-ch; d.up != nil {
				d.up.Close()
			}
		}
		return
	}
	var req request
	err := g.greet(c)
	if err == nil {
		req, err = readRequest(c)
	}
	if err != nil {
		cancel()
		if d := <-ch; d.up != nil {
			d.up.Close()
		}
		return
	}
	// The core may take a while to start (DefaultWait), and then to reach
	// the destination (replyTimeout).
	c.SetDeadline(time.Time{})
	d := <-ch
	if d.err != nil {
		c.Write(reply(repFailure, netip.AddrPort{}))
		return
	}
	up := d.up
	switch req.cmd {
	case cmdUDPAssociate:
		// UDP goes to the core's inbound sealed, datagram by datagram: the
		// connection is only the association's lifetime.
		up.Close()
		g.associate(s)
		return
	case cmdConnect:
	default:
		c.Write(reply(repNotSupported, netip.AddrPort{}))
		return
	}
	sealed, err := seal(up, s.target, req.dst)
	if err != nil {
		c.Write(reply(repFailure, netip.AddrPort{}))
		return
	}
	// Shadowsocks has no answer to a request: the core reaches the
	// destination once the first bytes come, and a failure closes the
	// connection then.
	if _, err := c.Write(reply(0, netip.AddrPort{})); err != nil {
		return
	}
	relay(c, sealed, &g.up, &g.down)
}

// seal opens, over up (a connection to t), a connection to dst through t's
// inbound.
func seal(up net.Conn, t Target, dst M.Socksaddr) (net.Conn, error) {
	method, err := shadowaead_2022.NewWithPassword(t.Key.Method, t.Key.Password, nil)
	if err != nil {
		return nil, err
	}
	up.SetDeadline(time.Now().Add(handshakeTimeout))
	sc, err := method.DialConn(up, dst)
	if err != nil {
		return nil, err
	}
	up.SetDeadline(time.Time{})
	return sealedConn{sc, up}, nil
}

// sealedConn is a connection through a core's inbound that half-closes
// (relay) the way TCP does: the stream is sealed chunk by chunk, so the
// end of what one side sends is the end of the TCP stream under it.
type sealedConn struct {
	net.Conn
	tcp net.Conn
}

func (c sealedConn) CloseWrite() error {
	if cw, ok := c.tcp.(interface{ CloseWrite() error }); ok {
		return cw.CloseWrite()
	}
	return c.Conn.Close()
}

var (
	errVersion = errors.New("socksgate: not SOCKS5")
	errMethod  = errors.New("socksgate: no acceptable authentication method")
	errAuth    = errors.New("socksgate: wrong credentials")
)

// greet takes the client's greeting and, unless the gate is open,
// checks its credentials (RFC 1928, 1929).
func (g *Gate) greet(c net.Conn) error {
	var hdr [2]byte
	if _, err := io.ReadFull(c, hdr[:]); err != nil {
		return err
	}
	if hdr[0] != 5 {
		return errVersion
	}
	methods := make([]byte, hdr[1])
	if _, err := io.ReadFull(c, methods); err != nil {
		return err
	}
	var noAuth, userPass bool
	for _, m := range methods {
		noAuth = noAuth || m == 0
		userPass = userPass || m == 2
	}
	switch {
	case g.open && noAuth:
		_, err := c.Write([]byte{5, 0})
		return err
	case userPass:
		if _, err := c.Write([]byte{5, 2}); err != nil {
			return err
		}
	default:
		c.Write([]byte{5, 0xff})
		return errMethod
	}
	user, pass, err := readUserPass(c)
	if err != nil {
		return err
	}
	// An open gate takes whatever a program was set up with.
	ok := g.open || g.known(user, pass)
	if !ok {
		c.Write([]byte{1, 1})
		return errAuth
	}
	_, err = c.Write([]byte{1, 0})
	return err
}

func readUserPass(c net.Conn) (user, pass []byte, err error) {
	var b [2]byte
	if _, err = io.ReadFull(c, b[:]); err != nil {
		return nil, nil, err
	}
	if b[0] != 1 {
		return nil, nil, errors.New("socksgate: bad authentication version")
	}
	user = make([]byte, b[1])
	if _, err = io.ReadFull(c, user); err != nil {
		return nil, nil, err
	}
	if _, err = io.ReadFull(c, b[:1]); err != nil {
		return nil, nil, err
	}
	pass = make([]byte, b[0])
	_, err = io.ReadFull(c, pass)
	return user, pass, err
}

// known reports whether user and pass are Auth or Guest.
func (g *Gate) known(user, pass []byte) bool {
	own := equal(user, g.auth.User) && equal(pass, g.auth.Pass)
	guest := g.guest.Set() && equal(user, g.guest.User) && equal(pass, g.guest.Pass)
	return own || guest
}

func equal(got []byte, want string) bool {
	return subtle.ConstantTimeCompare(got, []byte(want)) == 1
}

// dialCore connects s to the current core, waiting for one during a swap;
// seal then opens the connection to the destination over it.
func (g *Gate) dialCore(ctx context.Context, s *session) (net.Conn, error) {
	ctx, cancel := context.WithTimeout(ctx, g.wait)
	defer cancel()
	for {
		g.mu.Lock()
		t, gen, changed, closed := g.target, g.gen, g.changed, g.closed
		g.mu.Unlock()
		if closed {
			return nil, net.ErrClosed
		}
		if !t.Valid() {
			select {
			case <-changed:
				continue
			case <-ctx.Done():
				return nil, errors.New("socksgate: no core is running")
			}
		}
		var d net.Dialer
		up, err := d.DialContext(ctx, "tcp", t.Addr.String())
		if err != nil {
			return nil, err
		}
		g.mu.Lock()
		if g.closed || g.gen != gen {
			// The core changed while this connected: to the next one.
			g.mu.Unlock()
			up.Close()
			continue
		}
		s.core, s.gen, s.target = up, gen, t
		g.mu.Unlock()
		return up, nil
	}
}

// relay copies between the client and the core until both sides are done,
// counting what goes up and down. A side that finishes writing is
// half-closed on the other; an error on either closes both.
func relay(c, up net.Conn, sent, received *atomic.Int64) {
	done := make(chan struct{})
	go func() {
		defer close(done)
		pipe(up, c, sent)
	}()
	pipe(c, up, received)
	<-done
}

func pipe(dst, src net.Conn, n *atomic.Int64) {
	if _, err := io.Copy(counter{dst, n}, src); err != nil {
		dst.Close()
		src.Close()
		return
	}
	if cw, ok := dst.(interface{ CloseWrite() error }); ok {
		cw.CloseWrite()
	} else {
		dst.Close()
	}
}

// counter adds what is written through it to n as it goes, so that the
// rate is seen while a long download lasts.
type counter struct {
	w io.Writer
	n *atomic.Int64
}

func (c counter) Write(b []byte) (int, error) {
	n, err := c.w.Write(b)
	c.n.Add(int64(n))
	return n, err
}
