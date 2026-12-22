// Package subscription downloads subscriptions and parses them into nodes.
//
// Supported formats, detected automatically: base64-encoded link lists, plain
// link lists, Clash / mihomo YAML, sing-box JSON and Xray JSON (one config or
// a list of them, as Remnawave serves them). One bad entry never fails the
// whole subscription; it is reported in Result.Skipped instead.
package subscription

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	"go.yaml.in/yaml/v3"

	"coreshift/engine/internal/node"
)

type Format string

const (
	FormatBase64  Format = "base64"
	FormatLinks   Format = "links"
	FormatClash   Format = "clash"
	FormatSingBox Format = "sing-box"
	FormatXray    Format = "xray-json"
)

type Result struct {
	Format Format
	Nodes  []node.Node
	// Skipped holds the first MaxSkipped entries that could not be used;
	// SkippedTotal counts all of them, so a junk list of any size stays small.
	Skipped      []Skipped
	SkippedTotal int
	// Auto is the fingerprints, in list order, of the servers the panel put
	// into an automatic selection group (an Xray balancer): when one of them
	// stops answering, the next is to take over. Empty when there is none.
	Auto []string
	// Routing is the split of traffic the panel sent with its servers (an
	// Xray config's routing and dns), nil when it sent none.
	Routing *Routing
}

// Skipped describes an entry that could not be used. It never contains
// credentials: entries are identified by position and kind only.
type Skipped struct {
	Index  int    // 1-based line or list position
	Kind   string // link scheme or proxy type
	Reason string
}

func (s Skipped) String() string {
	return fmt.Sprintf("#%d (%s): %s", s.Index, s.Kind, s.Reason)
}

// Limits on what is kept of the entries that were skipped: a 16 MB list of
// junk lines would otherwise make hundreds of thousands of them, stored and
// sent to the interface with every request.
const (
	MaxSkipped       = 100
	maxSkippedKind   = 64
	maxSkippedReason = 200
)

// skip records an entry that could not be used. Kind comes from the
// subscription's own text, so it is cleaned like a name.
func (r *Result) skip(s Skipped) {
	r.SkippedTotal++
	if len(r.Skipped) >= MaxSkipped {
		return
	}
	s.Kind = node.CleanText(s.Kind, maxSkippedKind)
	s.Reason = node.CleanText(s.Reason, maxSkippedReason)
	r.Skipped = append(r.Skipped, s)
}

// SkippedMore is how many skipped entries are not in Skipped.
func (r Result) SkippedMore() int { return max(r.SkippedTotal-len(r.Skipped), 0) }

var ErrNoNodes = errors.New("subscription contains no usable nodes")

// MaxNodes is how many servers of one subscription are kept. Real ones list
// tens, rarely hundreds; a list of many thousands would only make every
// screen, latency test and lookup slow.
const MaxNodes = 5000

// limitNodes keeps the first max nodes and says so in Skipped, so the user
// learns why the rest are missing.
func limitNodes(res *Result, max int) {
	if len(res.Nodes) <= max {
		return
	}
	extra := len(res.Nodes) - max
	res.Nodes = slices.Clip(res.Nodes[:max])
	kept := make(map[string]bool, max)
	for i := range res.Nodes {
		kept[res.Nodes[i].Fingerprint()] = true
	}
	res.Auto = slices.DeleteFunc(res.Auto, func(fp string) bool { return !kept[fp] })
	// Appended directly: this one is kept even when the cap on Skipped is
	// reached, so the user learns why the rest of the servers are missing.
	res.SkippedTotal++
	res.Skipped = append(res.Skipped, Skipped{Index: max + 1, Kind: "limit",
		Reason: fmt.Sprintf("the subscription lists %d servers; only the first %d are kept, %d left out", max+extra, max, extra)})
}

// dropExactTwins leaves out a server listed again with the same name and
// the same everything else: three identical lines would show three rows
// one cannot tell apart. Servers that differ in name alone stay.
func dropExactTwins(res *Result) {
	seen := make(map[string]bool, len(res.Nodes))
	res.Nodes = slices.DeleteFunc(res.Nodes, func(n node.Node) bool {
		key := n.Fingerprint() + "\x00" + n.Name
		if seen[key] {
			return true
		}
		seen[key] = true
		return false
	})
	inAuto := make(map[string]bool, len(res.Auto))
	res.Auto = slices.DeleteFunc(res.Auto, func(fp string) bool {
		if inAuto[fp] {
			return true
		}
		inAuto[fp] = true
		return false
	})
}

// Parse detects the format of a subscription body and parses it. It never
// panics: a parser bug fails the entry it met, or at worst the body, with
// an error.
func Parse(body []byte) (res Result, err error) {
	defer func() {
		if r := recover(); r != nil {
			logPanic(r)
			res, err = Result{}, errors.New("the subscription could not be read: it is malformed")
		}
	}()
	body = bytes.TrimSpace(bytes.TrimPrefix(body, []byte("\xef\xbb\xbf")))
	if len(body) == 0 {
		return Result{}, errors.New("subscription is empty")
	}
	switch {
	case isINI(body):
		return Result{}, errors.New("unrecognized subscription format: a Surge / Loon / Quantumult config; ask the provider for a link for v2rayN, Clash or sing-box")
	case body[0] == '{' || body[0] == '[':
		res, err = parseJSON(body)
	case looksLikeLinks(body):
		res = parseLinks(body)
	case looksLikeClash(body):
		res, err = parseClash(body)
	case onlyComments(body):
		return Result{}, ErrNoNodes
	default:
		dec, derr := decodeBase64(string(body))
		if derr != nil {
			dec, derr = decodeBase64(base64Block(string(body)))
		}
		if derr != nil || !looksLikeLinks(bytes.TrimSpace(dec)) {
			return Result{}, errors.New("unrecognized subscription format")
		}
		res = parseLinks(bytes.TrimSpace(dec))
		res.Format = FormatBase64
	}
	if err != nil {
		return Result{}, err
	}
	dropExactTwins(&res)
	limitNodes(&res, MaxNodes)
	if len(res.Nodes) == 0 {
		if res.SkippedTotal > 0 {
			return res, fmt.Errorf("%w (%d entries skipped, first: %s)", ErrNoNodes, res.SkippedTotal, res.Skipped[0])
		}
		return res, ErrNoNodes
	}
	return res, nil
}

// linkProbeLines is how many lines looksLikeLinks reads for a share link:
// providers put a greeting, Shadowrocket's STATUS= / REMARKS= or a
// generator's note above the links.
const linkProbeLines = 20

// looksLikeLinks reports whether the body is a list of share links: the
// first line that is not blank or a comment is one, or one of the next few
// is a link of a proxy scheme (not http, which a note may well quote).
func looksLikeLinks(b []byte) bool {
	seen := 0
	for _, line := range splitLines(string(b)) {
		if line = strings.TrimSpace(line); line == "" || isComment(line) {
			continue
		}
		scheme, ok := linkScheme(line)
		if ok && (seen == 0 || proxySchemes[scheme]) {
			return true
		}
		if seen++; seen >= linkProbeLines {
			break
		}
	}
	return false
}

// proxySchemes are the share link schemes known to carry a server, ours
// and the ones panels emit that we do not support yet.
var proxySchemes = map[string]bool{
	"vless": true, "vmess": true, "trojan": true, "ss": true, "ssr": true,
	"hysteria2": true, "hy2": true, "hysteria": true, "tuic": true, "anytls": true,
	"wireguard": true, "wg": true, "socks": true, "socks5": true,
}

// linkScheme returns the lower-case scheme of a "scheme://…" line.
func linkScheme(line string) (string, bool) {
	scheme, _, ok := strings.Cut(line, "://")
	if !ok || scheme == "" || len(scheme) > 16 {
		return "", false
	}
	for _, r := range scheme {
		if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9') {
			return "", false
		}
	}
	return strings.ToLower(scheme), true
}

// isHeaderLine reports a "KEY=value" line, as Shadowrocket's STATUS= and
// REMARKS= that panels put above the links.
func isHeaderLine(line string) bool {
	key, _, ok := strings.Cut(line, "=")
	if !ok || key == "" || strings.Contains(line, "://") {
		return false
	}
	for _, r := range key {
		if !(r >= 'A' && r <= 'Z' || r == '_' || r == '-') {
			return false
		}
	}
	return true
}

// skipKind is what Skipped.Kind shows for a proxy type read from the
// subscription: the type when it looks like one, else "unknown", so no
// stray value (a password in the wrong field) is kept or shown.
func skipKind(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	if s == "" || len(s) > 20 {
		return "unknown"
	}
	for _, r := range s {
		if !(r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == '-' || r == '_') {
			return "unknown"
		}
	}
	return s
}

// onlyComments reports a body of comments and blank lines only.
func onlyComments(b []byte) bool {
	for _, line := range splitLines(string(b)) {
		if line = strings.TrimSpace(line); line != "" && !isComment(line) {
			return false
		}
	}
	return true
}

// isINI reports a Surge / Loon / Quantumult style config, whose first line
// is a section header such as "[General]" or "[Proxy]".
func isINI(b []byte) bool {
	line, _, _ := strings.Cut(string(b), "\n")
	line = strings.TrimSpace(line)
	if len(line) < 3 || line[0] != '[' || line[len(line)-1] != ']' {
		return false
	}
	for _, r := range line[1 : len(line)-1] {
		if !(r >= 'A' && r <= 'Z' || r >= 'a' && r <= 'z' || r == ' ') {
			return false
		}
	}
	return true
}

func isComment(line string) bool {
	return strings.HasPrefix(line, "#") || strings.HasPrefix(line, "//")
}

// splitLines splits on "\n", "\r\n" and a lone "\r" (classic Mac), with no
// limit on a line's length: the body already has one.
func splitLines(s string) []string {
	return strings.FieldsFunc(s, func(r rune) bool { return r == '\n' || r == '\r' })
}

// base64Block returns the longest run of lines that consist of base64
// characters only, for a base64 body a provider wrapped in a greeting or a
// trailing note.
func base64Block(s string) string {
	var best, cur []string
	size, curSize := 0, 0
	for _, line := range splitLines(s) {
		line = strings.TrimSpace(line)
		if line != "" && strings.Trim(line, "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789+/=_-") == "" {
			cur, curSize = append(cur, line), curSize+len(line)
			if curSize > size {
				best, size = cur, curSize
			}
			continue
		}
		cur, curSize = nil, 0
	}
	return strings.Join(best, "")
}

func looksLikeClash(b []byte) bool {
	return bytes.HasPrefix(b, []byte("proxies:")) || bytes.Contains(b, []byte("\nproxies:"))
}

func parseLinks(b []byte) Result {
	res := Result{Format: FormatLinks}
	idx := 0
	started := false
	for _, line := range splitLines(string(b)) {
		if line = strings.TrimSpace(line); line == "" || isComment(line) || isHeaderLine(line) {
			continue
		}
		scheme, isLink := linkScheme(line)
		if !isLink && !started {
			continue // a greeting or note above the links
		}
		started = true
		idx++
		n, err := ParseLink(line)
		if err != nil {
			// Never the line itself: it may be a link with a typo, carrying
			// a password.
			if !isLink {
				scheme = "unknown"
			}
			res.skip(Skipped{Index: idx, Kind: scheme, Reason: unwrapScheme(err)})
			continue
		}
		res.Nodes = append(res.Nodes, n)
	}
	return res
}

// unwrapScheme drops the "scheme: " prefix ParseLink adds, since Skipped.Kind has it.
func unwrapScheme(err error) string {
	_, msg, ok := strings.Cut(err.Error(), ": ")
	if !ok {
		return err.Error()
	}
	return msg
}

// clashTextKeys are the Clash fields that are text even when they look
// like a number.
var clashTextKeys = map[string]bool{
	"name": true, "server": true, "password": true, "uuid": true, "short-id": true,
	"public-key": true, "private-key": true, "pre-shared-key": true, "obfs-password": true,
	"auth": true, "auth-str": true, "servername": true, "sni": true, "path": true, "host": true,
	"Host": true, "grpc-service-name": true, "username": true,
}

// keepTextScalars puts back the text of the clashTextKeys values YAML
// decoded as numbers in m, from n, the same mapping as a node tree. Aliases
// and merges are left as decoded.
func keepTextScalars(m map[string]any, n *yaml.Node, depth int) {
	if n.Kind != yaml.MappingNode || depth > 4 {
		return
	}
	for i := 0; i+1 < len(n.Content); i += 2 {
		k, v := n.Content[i].Value, n.Content[i+1]
		switch v.Kind {
		case yaml.ScalarNode:
			if clashTextKeys[k] && (v.Tag == "!!int" || v.Tag == "!!float") {
				if _, ok := m[k]; ok {
					m[k] = v.Value
				}
			}
		case yaml.MappingNode:
			if sub, ok := m[k].(map[string]any); ok {
				keepTextScalars(sub, v, depth+1)
			}
		case yaml.SequenceNode:
			list, ok := m[k].([]any)
			if !ok || len(list) != len(v.Content) {
				continue
			}
			for j, e := range list {
				if sub, ok := e.(map[string]any); ok {
					keepTextScalars(sub, v.Content[j], depth+1)
				}
			}
		}
	}
}

func parseClash(b []byte) (Result, error) {
	var doc struct {
		Proxies []map[string]any `yaml:"proxies"`
	}
	if err := yaml.Unmarshal(b, &doc); err != nil {
		return Result{}, fmt.Errorf("invalid Clash YAML: %w", err)
	}
	// The same, as written: YAML reads an unquoted 0123 as the number 83,
	// which a password, uuid or short id must not become.
	var raw struct {
		Proxies []yaml.Node `yaml:"proxies"`
	}
	if yaml.Unmarshal(b, &raw) == nil && len(raw.Proxies) == len(doc.Proxies) {
		for i := range doc.Proxies {
			keepTextScalars(doc.Proxies[i], &raw.Proxies[i], 0)
		}
	}
	res := Result{Format: FormatClash}
	for i, p := range doc.Proxies {
		f := fields(p)
		n, err := safely(func() (node.Node, error) { return clashProxy(f) })
		if err != nil {
			res.skip(Skipped{Index: i + 1, Kind: skipKind(f.str("type")), Reason: err.Error()})
			continue
		}
		res.Nodes = append(res.Nodes, n)
	}
	return res, nil
}

func parseJSON(b []byte) (Result, error) {
	if b[0] == '[' {
		// Some bots serve the share links as a JSON list of strings.
		var links []string
		if json.Unmarshal(b, &links) == nil {
			return parseLinks([]byte(strings.Join(links, "\n"))), nil
		}
		var list []fields
		if err := json.Unmarshal(b, &list); err != nil {
			return Result{}, jsonError(err)
		}
		return parseXrayJSON(list)
	}
	var doc fields
	if err := json.Unmarshal(b, &doc); err != nil {
		return Result{}, jsonError(err)
	}
	outbounds := doc.list("outbounds")
	for _, o := range outbounds {
		// Xray names the kind of an outbound "protocol", sing-box "type".
		if o.str("protocol") != "" {
			return parseXrayJSON([]fields{doc})
		}
	}
	if _, template := doc["remnawave"]; template {
		return parseXrayJSON([]fields{doc})
	}
	res := Result{Format: FormatSingBox}
	for i, o := range append(outbounds, doc.list("endpoints")...) {
		typ := o.str("type")
		if singBoxGroupTypes[typ] {
			continue
		}
		n, err := safely(func() (node.Node, error) { return singBoxOutbound(o) })
		if err != nil {
			res.skip(Skipped{Index: i + 1, Kind: skipKind(typ), Reason: err.Error()})
			continue
		}
		res.Nodes = append(res.Nodes, n)
	}
	return res, nil
}

// jsonError words a JSON decoding error without Go's type names: a body of
// the wrong shape ("[1,2,3]") is said so, broken syntax as the decoder says.
func jsonError(err error) error {
	var typeErr *json.UnmarshalTypeError
	if errors.As(err, &typeErr) {
		return errors.New("invalid JSON: neither a sing-box nor an Xray config")
	}
	return fmt.Errorf("invalid JSON: %w", err)
}
