// Package subscription downloads subscriptions and parses them into nodes.
//
// Supported formats, detected automatically: base64-encoded link lists, plain
// link lists, Clash / mihomo YAML, sing-box JSON and Xray JSON (one config or
// a list of them, as Remnawave serves them). One bad entry never fails the
// whole subscription; it is reported in Result.Skipped instead.
package subscription

import (
	"bufio"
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
	case body[0] == '{' || body[0] == '[':
		res, err = parseJSON(body)
	case looksLikeLinks(body):
		res = parseLinks(body)
	case looksLikeClash(body):
		res, err = parseClash(body)
	default:
		dec, derr := decodeBase64(string(body))
		if derr != nil || !looksLikeLinks(bytes.TrimSpace(dec)) {
			return Result{}, errors.New("unrecognized subscription format")
		}
		res = parseLinks(bytes.TrimSpace(dec))
		res.Format = FormatBase64
	}
	if err != nil {
		return Result{}, err
	}
	limitNodes(&res, MaxNodes)
	if len(res.Nodes) == 0 {
		if res.SkippedTotal > 0 {
			return res, fmt.Errorf("%w (%d entries skipped, first: %s)", ErrNoNodes, res.SkippedTotal, res.Skipped[0])
		}
		return res, ErrNoNodes
	}
	return res, nil
}

// looksLikeLinks reports whether the first line that is not blank or a
// comment is a share link.
func looksLikeLinks(b []byte) bool {
	var line string
	for rest := string(b); rest != ""; {
		line, rest, _ = strings.Cut(rest, "\n")
		if line = strings.TrimSpace(line); line != "" && !strings.HasPrefix(line, "#") {
			break
		}
	}
	scheme, _, ok := strings.Cut(line, "://")
	if !ok || scheme == "" {
		return false
	}
	for _, r := range scheme {
		if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9') {
			return false
		}
	}
	return true
}

func looksLikeClash(b []byte) bool {
	return bytes.HasPrefix(b, []byte("proxies:")) || bytes.Contains(b, []byte("\nproxies:"))
}

func parseLinks(b []byte) Result {
	res := Result{Format: FormatLinks}
	sc := bufio.NewScanner(bytes.NewReader(b))
	sc.Buffer(make([]byte, 64<<10), 1<<20)
	idx := 0
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") || strings.HasPrefix(line, "//") {
			continue
		}
		idx++
		n, err := ParseLink(line)
		if err != nil {
			scheme, _, _ := strings.Cut(line, "://")
			res.skip(Skipped{Index: idx, Kind: strings.ToLower(scheme), Reason: unwrapScheme(err)})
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

func parseClash(b []byte) (Result, error) {
	var doc struct {
		Proxies []map[string]any `yaml:"proxies"`
	}
	if err := yaml.Unmarshal(b, &doc); err != nil {
		return Result{}, fmt.Errorf("invalid Clash YAML: %w", err)
	}
	res := Result{Format: FormatClash}
	for i, p := range doc.Proxies {
		f := fields(p)
		n, err := safely(func() (node.Node, error) { return clashProxy(f) })
		if err != nil {
			res.skip(Skipped{Index: i + 1, Kind: f.str("type"), Reason: err.Error()})
			continue
		}
		res.Nodes = append(res.Nodes, n)
	}
	return res, nil
}

func parseJSON(b []byte) (Result, error) {
	if b[0] == '[' {
		var list []fields
		if err := json.Unmarshal(b, &list); err != nil {
			return Result{}, fmt.Errorf("invalid JSON: %w", err)
		}
		return parseXrayJSON(list)
	}
	var doc fields
	if err := json.Unmarshal(b, &doc); err != nil {
		return Result{}, fmt.Errorf("invalid JSON: %w", err)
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
			res.skip(Skipped{Index: i + 1, Kind: typ, Reason: err.Error()})
			continue
		}
		res.Nodes = append(res.Nodes, n)
	}
	return res, nil
}
