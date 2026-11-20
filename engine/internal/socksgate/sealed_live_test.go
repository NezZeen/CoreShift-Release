package socksgate

import (
	"bytes"
	"net"
	"net/netip"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"coreshift/engine/internal/core"
	"coreshift/engine/internal/node"

	"go.yaml.in/yaml/v3"
)

// freePort is a loopback port nothing listens on right now.
func freePort(t *testing.T) netip.AddrPort {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	return netip.MustParseAddrPort(l.Addr().String())
}

// udpEcho answers every datagram with "echo:" and it.
func udpEcho(t *testing.T) netip.AddrPort {
	t.Helper()
	pc, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { pc.Close() })
	go func() {
		buf := make([]byte, 2048)
		for {
			n, from, err := pc.ReadFrom(buf)
			if err != nil {
				return
			}
			pc.WriteTo(append([]byte("echo:"), buf[:n]...), from)
		}
	}()
	return netip.MustParseAddrPort(pc.LocalAddr().String())
}

// exchange sends pkt to at from a socket of its own and returns the answer,
// or nil when none comes.
func exchange(t *testing.T, at netip.AddrPort, pkt []byte) []byte {
	t.Helper()
	c, err := net.DialUDP("udp", nil, net.UDPAddrFromAddrPort(at))
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	c.Write(pkt)
	c.SetReadDeadline(time.Now().Add(2 * time.Second))
	buf := make([]byte, 2048)
	n, err := c.Read(buf)
	if err != nil {
		return nil
	}
	return buf[:n]
}

// TestMihomoUDPOnlyThroughTheKey runs a real mihomo (MIHOMO_BIN) with the
// configuration the engine writes, everything going direct: its SOCKS
// relay used to pass anyone's datagrams, credentials or not, so any app on
// the device could send through the server. Now nothing gets through
// without the key, and the gate's own relay carries UDP as before.
func TestMihomoUDPOnlyThroughTheKey(t *testing.T) {
	bin := os.Getenv("MIHOMO_BIN")
	if bin == "" {
		t.Skip("MIHOMO_BIN not set")
	}
	a, _ := core.ByKind(core.Mihomo)
	o := core.Options{Listen: freePort(t), Auth: core.NewSOCKSAuth()}
	o.UDPRelay = core.NewUDPRelay(freePort(t))
	n := &node.Node{Protocol: node.Shadowsocks, Server: "192.0.2.1", Port: 8388, Cipher: "aes-128-gcm", Password: "x"}
	raw, err := a.Render(n, o)
	if err != nil {
		t.Fatal(err)
	}
	var cfg map[string]any
	if err := yaml.Unmarshal(raw, &cfg); err != nil {
		t.Fatal(err)
	}
	cfg["rules"] = []string{"MATCH,DIRECT"} // no server to reach
	raw, _ = yaml.Marshal(cfg)
	dir := t.TempDir()
	path := filepath.Join(dir, a.ConfigName())
	if err := os.WriteFile(path, raw, 0o600); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(bin, a.RunArgs(path, dir)...)
	var out bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &out
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { cmd.Process.Kill(); cmd.Wait() }()
	deadline := time.Now().Add(10 * time.Second)
	for {
		c, err := net.Dial("tcp", o.Listen.String())
		if err == nil {
			c.Close()
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("mihomo did not start:\n%s", out.String())
		}
		time.Sleep(100 * time.Millisecond)
	}

	echo := udpEcho(t)
	probe := datagram(echo, "leak")
	if got := exchange(t, o.Listen, probe); got != nil {
		t.Errorf("mihomo's SOCKS port relayed a datagram without credentials: %q", got)
	}
	if got := exchange(t, o.UDPRelay.Listen, probe); got != nil {
		t.Errorf("the relay took a datagram not sealed with the key: %q", got)
	}

	g, err := Listen(Config{Listen: freePort(t), Auth: core.NewSOCKSAuth()})
	if err != nil {
		t.Fatal(err)
	}
	defer g.Close()
	g.SetTarget(Target{Addr: o.Listen, Auth: o.Auth, UDP: o.UDPRelay})
	relay, _ := associate(t, g.Addr(), g.auth)
	got := exchange(t, relay, datagram(echo, "hello"))
	want := append(appendAddr([]byte{0, 0, 0}, echo), "echo:hello"...)
	if !bytes.Equal(got, want) {
		t.Fatalf("through the gate: got %q, want %q\n%s", got, want, out.String())
	}
	if tr := g.Traffic(); tr.Up != 5 || tr.Down != 10 {
		t.Errorf("traffic %+v, want 5 up and 10 down", tr)
	}
}
