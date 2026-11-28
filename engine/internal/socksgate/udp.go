package socksgate

import (
	"net"
	"net/netip"
)

// associate serves a client's UDP ASSOCIATE (the TUN layer without a key,
// or a program set to the proxy, sends UDP this way: DNS, QUIC, games,
// calls). The gate opens a UDP relay of its own on loopback and names it
// to the client; datagrams then go client → gate → the core's inbound,
// sealed (associateSealed), and back, counted on the way. The association
// lasts as long as the client's connection.
func (g *Gate) associate(s *session) {
	c := s.client
	pc, err := net.ListenUDP("udp", net.UDPAddrFromAddrPort(netip.AddrPortFrom(g.Addr().Addr(), 0)))
	if err != nil {
		c.Write(reply(repFailure, netip.AddrPort{}))
		return
	}
	g.mu.Lock()
	if _, ok := g.conns[s]; !ok {
		// Closed meanwhile: the core was swapped or the gate closed.
		g.mu.Unlock()
		pc.Close()
		return
	}
	s.udp = pc
	g.mu.Unlock()
	own := pc.LocalAddr().(*net.UDPAddr).AddrPort()
	g.associateSealed(c, pc, own, s.target)
}

// payload is the length of a SOCKS5 UDP datagram's data, without its
// header.
func payload(pkt []byte) int { return len(pkt) - udpHeaderLen(pkt) }

func unmap(a netip.AddrPort) netip.AddrPort { return netip.AddrPortFrom(a.Addr().Unmap(), a.Port()) }
