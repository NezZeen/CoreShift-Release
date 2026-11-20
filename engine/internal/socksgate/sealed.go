package socksgate

import (
	"encoding/binary"
	"errors"
	"io"
	"net"
	"net/netip"

	"coreshift/engine/internal/core"

	"github.com/sagernet/sing-shadowsocks/shadowaead_2022"
	M "github.com/sagernet/sing/common/metadata"
)

// associateSealed serves a UDP ASSOCIATE for a core whose UDP goes to a
// Shadowsocks 2022 inbound (core.UDPRelay) rather than to its SOCKS relay:
// the gate's relay at pc takes the client's SOCKS datagrams, seals each
// for the core with the key, and unseals the answers. Shadowsocks names a
// destination the way SOCKS does, so a datagram changes only its frame.
// The association lasts as long as the client's connection.
func (g *Gate) associateSealed(c net.Conn, pc *net.UDPConn, own netip.AddrPort, r *core.UDPRelay) {
	fail := func() { c.Write(reply(repFailure, netip.AddrPort{})) }
	method, err := shadowaead_2022.NewWithPassword(r.Method, r.Password, nil)
	if err != nil {
		fail()
		return
	}
	conn, err := net.DialUDP("udp", nil, net.UDPAddrFromAddrPort(r.Listen))
	if err != nil {
		fail()
		return
	}
	defer conn.Close()
	sealed := method.DialPacketConn(conn)
	if _, err := c.Write(reply(0, own)); err != nil {
		return
	}
	client := make(chan netip.AddrPort, 1)
	go g.sealUDP(pc, sealed, client)
	go g.unsealUDP(pc, sealed, client)
	io.Copy(io.Discard, c)
	// Returning closes pc (session.close); conn closes here: both loops end.
}

// sealUDP passes the client's datagrams from pc to the core, sealed. The
// client is the first sender on loopback, as in relayUDP; it is handed to
// unsealUDP once known.
func (g *Gate) sealUDP(pc *net.UDPConn, sealed net.PacketConn, known chan<- netip.AddrPort) {
	buf := make([]byte, 64<<10)
	var client netip.AddrPort
	for {
		n, from, err := pc.ReadFromUDPAddrPort(buf)
		if err != nil {
			if errors.Is(err, net.ErrClosed) {
				return
			}
			continue
		}
		from = unmap(from)
		if client.IsValid() && from != client || !client.IsValid() && !from.Addr().IsLoopback() {
			continue
		}
		if !client.IsValid() {
			client = from
			known <- client
		}
		dst, data, ok := splitDatagram(buf[:n])
		if !ok {
			continue
		}
		if _, err := sealed.WriteTo(data, dst); err == nil {
			g.up.Add(int64(len(data)))
		}
	}
}

// unsealUDP passes the core's answers to the client, framed for SOCKS.
func (g *Gate) unsealUDP(pc *net.UDPConn, sealed net.PacketConn, known <-chan netip.AddrPort) {
	buf := make([]byte, 64<<10)
	var client netip.AddrPort
	for {
		n, from, err := sealed.ReadFrom(buf)
		if err != nil {
			if errors.Is(err, net.ErrClosed) {
				return
			}
			continue // a datagram not sealed with the key, or a port unreachable
		}
		if !client.IsValid() {
			select {
			case client = <-known:
			default:
				continue // nothing asked yet
			}
		}
		pkt := appendSocksaddr([]byte{0, 0, 0}, M.SocksaddrFromNet(from))
		pkt = append(pkt, buf[:n]...)
		if _, err := pc.WriteToUDPAddrPort(pkt, client); err == nil {
			g.down.Add(int64(n))
		} else if errors.Is(err, net.ErrClosed) {
			return
		}
	}
}

// splitDatagram reads a SOCKS5 UDP datagram: its destination and data.
// Fragments (FRAG other than 0), which no client of the gate sends, are
// dropped, as RFC 1928 allows.
func splitDatagram(pkt []byte) (M.Socksaddr, []byte, bool) {
	n := udpHeaderLen(pkt)
	if n == 0 || pkt[2] != 0 {
		return M.Socksaddr{}, nil, false
	}
	var dst M.Socksaddr
	if pkt[3] == atypDomain {
		name := string(pkt[5 : 5+int(pkt[4])])
		dst = M.ParseSocksaddrHostPort(name, binary.BigEndian.Uint16(pkt[n-2:n]))
	} else {
		dst = M.SocksaddrFromNetIP(parseAddr(pkt[3:n]))
	}
	return dst, pkt[n:], true
}

// appendSocksaddr appends a as ATYP ADDR PORT, a name too.
func appendSocksaddr(b []byte, a M.Socksaddr) []byte {
	if a.IsFqdn() && len(a.Fqdn) <= 255 {
		b = append(b, atypDomain, byte(len(a.Fqdn)))
		b = append(b, a.Fqdn...)
		return binary.BigEndian.AppendUint16(b, a.Port)
	}
	return appendAddr(b, a.AddrPort())
}
