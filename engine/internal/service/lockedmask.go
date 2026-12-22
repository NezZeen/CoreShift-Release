package service

import (
	"bytes"
	"net/http"
	"net/netip"
	"net/url"
	"regexp"
	"sort"
	"strings"
	"sync"

	"coreshift/engine/internal/msg"
	"coreshift/engine/internal/node"
)

// The cores' lines, the failures of a connection and the results of the
// checks name the server they could not reach: «dial tcp host:443:
// connection refused». For a locked subscription (api_locked.go) the
// address, the names of the TLS and the transport, the path and the
// subscription's own address are hidden in every text the engine hands out:
// the event stream (and with it the app's journal, its export and the
// service's log), the status, the errors of requests and the results of the
// checks.

// lockedHidden replaces what a locked subscription keeps hidden.
const lockedHidden = "<hidden>"

// lockedMask is the set of what is hidden and the pattern that finds it.
type lockedMask struct {
	mu    sync.Mutex
	gen   uint64 // bumped when the subscriptions or the resolved addresses change
	built uint64
	ready bool
	have  bool            // a locked subscription exists
	re    *regexp.Regexp  // names, IPv4 addresses and long texts
	re6   *regexp.Regexp  // IPv6 addresses, which are short and carry colons themselves
	known map[string]bool // addresses a locked server's name resolved to
}

// touchMask makes the next text rebuild the set.
func (s *Service) touchMask() {
	s.mask.mu.Lock()
	s.mask.gen++
	s.mask.mu.Unlock()
}

// noteResolved remembers that a locked server's name resolved to a: the
// cores' lines say the address, not the name.
func (s *Service) noteResolved(host string, a netip.Addr) {
	if !a.IsValid() || !s.lockedTerm(host) {
		return
	}
	s.mask.mu.Lock()
	if s.mask.known == nil {
		s.mask.known = map[string]bool{}
	}
	if !s.mask.known[a.String()] {
		s.mask.known[a.String()] = true
		s.mask.gen++
	}
	s.mask.mu.Unlock()
}

// lockedTerm reports whether host is a name or an address of a server of a
// locked subscription.
func (s *Service) lockedTerm(host string) bool {
	st := s.Store()
	if st == nil || host == "" {
		return false
	}
	for _, sub := range st.Subscriptions() {
		if !sub.IsLocked() {
			continue
		}
		for _, n := range sub.Nodes {
			if strings.EqualFold(n.Server, host) {
				return true
			}
		}
	}
	return false
}

// nodeTerms are the texts of a server that tell where it is.
func nodeTerms(n *node.Node) []string {
	t := []string{n.Server, n.Transport.Host, n.Transport.Path, n.Transport.ServiceName}
	if n.TLS != nil {
		t = append(t, n.TLS.ServerName)
	}
	for k, v := range n.Transport.Headers {
		if strings.EqualFold(k, "host") {
			t = append(t, v)
		}
	}
	return t
}

// maskPattern builds the pattern from the locked subscriptions, leaving out
// what a subscription that is not locked has too: the user sees that in the
// app anyway.
func (s *Service) maskPattern() (re, re6 *regexp.Regexp, haveLocked bool) {
	st := s.Store()
	if st == nil {
		return nil, nil, false
	}
	open := map[string]bool{}
	hide := map[string]bool{}
	for _, sub := range st.Subscriptions() {
		locked := sub.IsLocked()
		set := open
		if locked {
			haveLocked = true
			set = hide
			if u, err := url.Parse(sub.URL); err == nil && u.Host != "" {
				hide[strings.ToLower(u.Hostname())] = true
			}
		}
		for i := range sub.Nodes {
			for _, t := range nodeTerms(&sub.Nodes[i]) {
				if t = strings.ToLower(strings.TrimSpace(t)); t != "" {
					set[t] = true
				}
			}
		}
	}
	s.mask.mu.Lock()
	for a := range s.mask.known {
		hide[a] = true
	}
	s.mask.mu.Unlock()
	var terms, terms6 []string
	for t := range hide {
		t = strings.Trim(t, "[]")
		if a, err := netip.ParseAddr(t); err == nil && a.Is6() {
			// «[::1]:443» in a line: the brackets and the port go with it,
			// and «::1» is too short for the rule below.
			if !open[t] {
				terms6 = append(terms6, regexp.QuoteMeta(t))
			}
			continue
		}
		// A short or generic text would hide ordinary words; a quote or a
		// backslash would break a JSON text.
		if open[t] || len(t) < 4 || t == "/" || strings.ContainsAny(t, "\"\\") {
			continue
		}
		terms = append(terms, regexp.QuoteMeta(t))
	}
	if len(terms) > 0 {
		sort.Slice(terms, func(i, j int) bool { return len(terms[i]) > len(terms[j]) })
		re = regexp.MustCompile(`(?i)(?:` + strings.Join(terms, "|") + `)(?::\d{1,5})?`)
	}
	if len(terms6) > 0 {
		sort.Slice(terms6, func(i, j int) bool { return len(terms6[i]) > len(terms6[j]) })
		alt := strings.Join(terms6, "|")
		// In brackets, with the port; bare, only when no hex digit or colon
		// touches it (so that «::1» is not cut out of «fe80::1»).
		re6 = regexp.MustCompile(`(?i)\[(?:` + alt + `)\](?::\d{1,5})?|(^|[^0-9a-f:.])(?:` + alt + `)($|[^0-9a-f:])`)
	}
	return re, re6, haveLocked
}

// A failed check of a server's certificate names what the certificate is
// valid for («x509: certificate is valid for origin.example, not sni.example»)
// and the authority it could not trust: the server's own names, which the
// link need not carry. They go whenever a locked subscription exists.
var (
	certNamesRe = regexp.MustCompile(`(?i)(certificate is valid for )[^"\\\n]+?(, not )`)
	certCARe    = regexp.MustCompile(`(?i)(candidate authority certificate )\\?"[^"\\]*\\?"`)
)

// hideLocked is text without the addresses of locked subscriptions.
func (s *Service) hideLocked(text string) string {
	if len(text) < 4 {
		return text
	}
	s.mask.mu.Lock()
	stale := !s.mask.ready || s.mask.built != s.mask.gen
	gen := s.mask.gen
	s.mask.mu.Unlock()
	if stale {
		re, re6, have := s.maskPattern()
		s.mask.mu.Lock()
		s.mask.re, s.mask.re6, s.mask.have, s.mask.built, s.mask.ready = re, re6, have, gen, true
		s.mask.mu.Unlock()
	}
	s.mask.mu.Lock()
	re, re6, have := s.mask.re, s.mask.re6, s.mask.have
	s.mask.mu.Unlock()
	if re6 != nil {
		text = re6.ReplaceAllString(text, "${1}"+lockedHidden+"${2}")
	}
	if re != nil {
		text = re.ReplaceAllString(text, lockedHidden)
	}
	if have {
		text = certNamesRe.ReplaceAllString(text, "${1}"+lockedHidden+"${2}")
		text = certCARe.ReplaceAllString(text, "${1}"+lockedHidden)
	}
	return text
}

// hideArgs is the texts of args without them.
func (s *Service) hideArgs(args map[string]any) map[string]any {
	if len(args) == 0 {
		return args
	}
	out := make(map[string]any, len(args))
	for k, v := range args {
		switch v := v.(type) {
		case string:
			out[k] = s.hideLocked(v)
		case map[string]any:
			out[k] = s.hideArgs(v)
		case msg.Msg:
			v.Args = s.hideArgs(v.Args)
			out[k] = v
		default:
			out[k] = v
		}
	}
	return out
}

// hideEvent is e without them.
func (s *Service) hideEvent(e Event) Event {
	if e.Kind == kindTraffic {
		return e
	}
	e.Line, e.Error = s.hideLocked(e.Line), s.hideLocked(e.Error)
	if len(e.Args) > 0 {
		e.Args = s.hideArgs(e.Args)
	}
	return e
}

// routesHidden are the answers that may carry a server's address: failures
// and results of checks of the connection.
var routesHidden = map[string]bool{
	"POST /v1/connect":   true,
	"POST /v1/reconnect": true,
	"POST /v1/checkup":   true,
	"POST /v1/leaktest":  true,
	"POST /v1/speedtest": true,
	"POST /v1/dnscheck":  true,
	"GET /v1/ip":         true,
	"GET /v1/status":     true,
}

// maskWriter holds back an answer, an error's or a route of routesHidden,
// and gives it out without the addresses of locked subscriptions. Other
// answers pass untouched.
type maskWriter struct {
	http.ResponseWriter
	svc      *Service
	all      bool
	code     int
	decided  bool
	buffered bool
	buf      bytes.Buffer
}

func (m *maskWriter) decide(code int) {
	if m.decided {
		return
	}
	m.decided, m.code = true, code
	m.buffered = m.all || code >= 400
	if !m.buffered {
		m.ResponseWriter.WriteHeader(code)
	}
}

func (m *maskWriter) WriteHeader(code int) { m.decide(code) }

func (m *maskWriter) Write(b []byte) (int, error) {
	m.decide(http.StatusOK)
	if m.buffered {
		return m.buf.Write(b)
	}
	return m.ResponseWriter.Write(b)
}

func (m *maskWriter) Unwrap() http.ResponseWriter { return m.ResponseWriter }

// finish gives out what was held back.
func (m *maskWriter) finish() {
	m.decide(http.StatusOK)
	if !m.buffered {
		return
	}
	body := m.svc.hideLocked(m.buf.String())
	m.ResponseWriter.Header().Del("Content-Length")
	m.ResponseWriter.WriteHeader(m.code)
	m.ResponseWriter.Write([]byte(body))
}
