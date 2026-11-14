package redact

import (
	"bufio"
	"os"
	"strings"
	"testing"
)

// probes reads testdata/probes.tsv, which the app's test reads too.
func probes(t *testing.T) [][2]string {
	t.Helper()
	f, err := os.Open("testdata/probes.tsv")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	var out [][2]string
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := sc.Text()
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		in, want, ok := strings.Cut(line, "\t")
		if !ok {
			t.Fatalf("no tab in %q", line)
		}
		if want == "=" {
			want = in
		}
		out = append(out, [2]string{in, want})
	}
	if len(out) < 20 {
		t.Fatalf("only %d probes", len(out))
	}
	return out
}

func TestProbes(t *testing.T) {
	for _, p := range probes(t) {
		if got := String(p[0]); got != p[1] {
			t.Errorf("String(%q)\n got %q\nwant %q", p[0], got, p[1])
		}
		if got := String(p[1]); got != p[1] {
			t.Errorf("not idempotent: String(%q) = %q", p[1], got)
		}
	}
}

func TestSecretsGone(t *testing.T) {
	for _, secret := range []string{"AbCdEfTOKEN123456", "11111111-2222-3333-4444-555555555555", "SuperSecretPass123",
		"YWVzLTI1Ni1nY206c2VjcmV0UGFzcw", "PUBKEYabc", "Secret42Pass", "ObfsPw", "yAnz5TF", "ivan.petrov", "Токен123"} {
		for _, p := range probes(t) {
			if strings.Contains(p[1], secret) {
				t.Errorf("%q left in %q", secret, p[1])
			}
		}
	}
}

func TestSites(t *testing.T) {
	cases := []struct{ in, want string }{
		{"inbound/tun[tun-in]: inbound connection to private-clinic.example:443", "inbound/tun[tun-in]: inbound connection to <site>:443"},
		{"open connection to www.example.org:443 using outbound/socks[proxy]: dial tcp 203.0.113.9:443: i/o timeout", "open connection to <site>:443 using outbound/socks[proxy]: dial tcp 203.0.113.9:443: i/o timeout"},
		{"/build/sing-box/route/conn.go:122 read config.json", "/build/sing-box/route/conn.go:122 read config.json"},
		{"dial vpn.example.net:443 for my-bank.example.ru", "dial vpn.example.net:443 for <site>"},
	}
	for _, c := range cases {
		if got := Sites(c.in, "vpn.example.net"); got != c.want {
			t.Errorf("Sites(%q)\n got %q\nwant %q", c.in, got, c.want)
		}
	}
}
