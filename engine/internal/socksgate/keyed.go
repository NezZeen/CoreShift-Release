package socksgate

import (
	"context"
	"errors"
	"io"
	"net"
	"sync"
	"time"

	"coreshift/engine/internal/core"

	"github.com/sagernet/sing-shadowsocks"
	"github.com/sagernet/sing-shadowsocks/shadowaead_2022"
	"github.com/sagernet/sing/common/bufio"
	M "github.com/sagernet/sing/common/metadata"
	N "github.com/sagernet/sing/common/network"
	"github.com/sagernet/sing/common/uot"
)

// The gate with a key (Config.Key): its port takes Shadowsocks 2022 rather
// than SOCKS, as the cores' inbounds do. Only the TUN layer and the
// engine's own requests use the gate then, and both have the key. A
// program that scans the loopback ports gets nothing back from it, no
// SOCKS greeting nor an error: on Android, where every app can reach
// loopback, an app kept out of the VPN cannot tell that a proxy listens.
//
// UDP comes over TCP too (sing's UDP over TCP, version 2, which the TUN
// layer's Shadowsocks outbound speaks): the gate needs no UDP port, which
// Windows may hold for itself, nor answers on one.

// keyed is the Shadowsocks side of a gate with a key.
type keyed struct {
	g   *Gate
	svc shadowsocks.Service
	// packets are the UDP sessions open, closed with the target's change.
	mu      sync.Mutex
	packets map[io.Closer]struct{}
}

// listenKeyed sets g up to take key on its port.
func (g *Gate) listenKeyed(key core.Key) error {
	k := &keyed{g: g, packets: map[io.Closer]struct{}{}}
	svc, err := shadowaead_2022.NewServiceWithPassword(key.Method, key.Password, 300, k, nil)
	if err != nil {
		return err
	}
	k.svc = svc
	g.keyed = k
	return nil
}

// handleKeyed serves one TCP connection to the keyed gate: its first bytes
// say, sealed, where it goes. One that is not sealed with the key is
// closed without a word.
func (g *Gate) handleKeyed(s *session) {
	ctx := context.WithValue(context.Background(), sessionKey{}, s)
	from := M.SocksaddrFromNet(s.client.RemoteAddr())
	s.client.SetDeadline(time.Now().Add(handshakeTimeout))
	g.keyed.svc.NewConnection(ctx, s.client, M.Metadata{Source: from})
}

type sessionKey struct{}

// NewConnection is a sealed connection to destination: it goes to the
// core's inbound, sealed again with the core's key; UDP over TCP goes there
// datagram by datagram.
func (k *keyed) NewConnection(ctx context.Context, conn net.Conn, metadata M.Metadata) error {
	s, _ := ctx.Value(sessionKey{}).(*session)
	if s == nil {
		return errors.New("socksgate: no session")
	}
	if metadata.Destination.Fqdn == uot.MagicAddress {
		req, err := uot.ReadRequest(conn)
		if err != nil {
			return err
		}
		s.client.SetDeadline(time.Time{})
		return k.packetsTo(ctx, uot.NewConn(conn, *req))
	}
	s.client.SetDeadline(time.Time{})
	up, err := k.g.dialCore(ctx, s)
	if err != nil {
		return err
	}
	sealed, err := seal(up, s.target, metadata.Destination)
	if err != nil {
		return err
	}
	relay(conn, sealed, &k.g.up, &k.g.down)
	return nil
}

// NewPacketConnection is UDP sent to the gate's port, which it does not
// open; the interface asks for it.
func (k *keyed) NewPacketConnection(ctx context.Context, conn N.PacketConn, _ M.Metadata) error {
	return k.packetsTo(ctx, conn)
}

// packetsTo passes conn's datagrams to the core's inbound, sealed with the
// core's key, and the answers back, counted. A swap of cores ends it; the
// client then starts another.
func (k *keyed) packetsTo(ctx context.Context, conn N.PacketConn) error {
	g := k.g
	t, ok := g.waitTarget(ctx)
	if !ok {
		conn.Close()
		return errors.New("socksgate: no core is running")
	}
	method, err := shadowaead_2022.NewWithPassword(t.Key.Method, t.Key.Password, nil)
	if err != nil {
		conn.Close()
		return err
	}
	raw, err := net.DialUDP("udp", nil, net.UDPAddrFromAddrPort(t.Addr))
	if err != nil {
		conn.Close()
		return err
	}
	up := method.DialPacketConn(raw)
	both := &closers{conn, up, raw}
	if !k.track(both) {
		both.Close()
		return nil
	}
	defer k.untrack(both)
	done := make(chan struct{}, 2)
	go func() {
		bufio.CopyPacketWithCounters(up, conn, conn, nil, []N.CountFunc{func(n int64) { g.up.Add(n) }})
		done <- struct{}{}
	}()
	go func() {
		bufio.CopyPacketWithCounters(conn, up, up, nil, []N.CountFunc{func(n int64) { g.down.Add(n) }})
		done <- struct{}{}
	}()
	<-done
	both.Close()
	<-done
	return nil
}

func (k *keyed) NewError(context.Context, error) {}

// track adds c to the sessions the target's change closes; false once the
// gate is closed.
func (k *keyed) track(c io.Closer) bool {
	k.g.mu.Lock()
	closed := k.g.closed
	k.g.mu.Unlock()
	if closed {
		return false
	}
	k.mu.Lock()
	k.packets[c] = struct{}{}
	k.mu.Unlock()
	return true
}

func (k *keyed) untrack(c io.Closer) {
	k.mu.Lock()
	delete(k.packets, c)
	k.mu.Unlock()
}

// closeSessions ends every UDP session.
func (k *keyed) closeSessions() {
	k.mu.Lock()
	for c := range k.packets {
		c.Close()
	}
	clear(k.packets)
	k.mu.Unlock()
}

// waitTarget is the current core, waiting for one during a swap.
func (g *Gate) waitTarget(ctx context.Context) (Target, bool) {
	ctx, cancel := context.WithTimeout(ctx, g.wait)
	defer cancel()
	for {
		g.mu.Lock()
		t, changed, closed := g.target, g.changed, g.closed
		g.mu.Unlock()
		if closed {
			return Target{}, false
		}
		if t.Valid() {
			return t, true
		}
		select {
		case <-changed:
		case <-ctx.Done():
			return Target{}, false
		}
	}
}

// closers closes all of its own at once.
type closers []io.Closer

func (cs *closers) Close() error {
	for _, c := range *cs {
		c.Close()
	}
	return nil
}
