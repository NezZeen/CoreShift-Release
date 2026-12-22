package subscription

import (
	"fmt"
	"net/netip"
	"regexp"
	"strconv"
	"strings"
)

// A panel such as Remnawave puts the split of traffic (what goes through
// the VPN, what around it, what is refused) into the routing of every Xray
// config it serves. CoreShift keeps it from the first config that has
// rules (the panel's template is the same in all of them, but for the
// servers) and applies it in the TUN layer, when the user lets it
// (store.Subscription.ProviderOff). The matchers stay in Xray's spelling,
// normalised; the TUN layer turns them into sing-box rules and looks up
// the geosite and geoip categories in the bases CoreShift already has.

// What a provider's rule does with what it matches.
const (
	RouteProxy  = "proxy"
	RouteDirect = "direct"
	RouteBlock  = "block"
)

// Limits on what is kept of a panel's routing: the subscription is stored
// and sent to the interface whole.
const (
	maxRoutingRules  = 2000
	maxRoutingItems  = 50000
	maxRoutingDNS    = 32
	maxRoutingNotes  = 20
	maxRoutingItemLn = 512
)

// Routing is the routing a panel sent with its servers.
type Routing struct {
	// Strategy is Xray's domainStrategy: "asis" (names are not looked up
	// for address rules), "ipifnonmatch" (looked up when no rule of names
	// matched) or "ipondemand" (looked up at the first rule of addresses).
	Strategy string        `json:"strategy,omitempty"`
	Rules    []RoutingRule `json:"rules"`
	DNS      []RoutingDNS  `json:"dns,omitempty"`
	// Skipped counts the rules left out (a matcher CoreShift has no
	// equivalent of, an outbound it cannot tell), SkippedItems the single
	// matchers left out of rules that are used, SkippedDNS the DNS servers.
	Skipped      int `json:"skipped,omitempty"`
	SkippedItems int `json:"skipped_items,omitempty"`
	SkippedDNS   int `json:"skipped_dns,omitempty"`
	// Notes say why, a few of them, without anything of the panel's own
	// names: "rule 3: user matcher".
	Notes []string `json:"notes,omitempty"`
}

// RoutingRule is one rule of the panel's, its conditions all at once; the
// entries of one condition are alternatives. Domains are "domain:x",
// "full:x", "keyword:x", "regexp:x" or "geosite:x"; IPs are addresses,
// subnets, "geoip:x" or "geoip:private"; Port is "443,1000-2000".
type RoutingRule struct {
	Action   string   `json:"action"`
	Domains  []string `json:"domains,omitempty"`
	IPs      []string `json:"ips,omitempty"`
	Port     string   `json:"port,omitempty"`
	Network  []string `json:"network,omitempty"`
	Protocol []string `json:"protocol,omitempty"`
}

// RoutingDNS is a DNS server of the panel's: an address, the names it is
// for and the addresses an answer must be in to be taken.
type RoutingDNS struct {
	Address   string   `json:"address"`
	Domains   []string `json:"domains,omitempty"`
	ExpectIPs []string `json:"expect_ips,omitempty"`
}

// Counts returns how many rules go through the VPN, around it and nowhere.
func (r *Routing) Counts() (proxy, direct, block int) {
	for _, rule := range r.Rules {
		switch rule.Action {
		case RouteDirect:
			direct++
		case RouteBlock:
			block++
		default:
			proxy++
		}
	}
	return
}

func (r *Routing) skip(rule int, why string) {
	r.Skipped++
	if len(r.Notes) < maxRoutingNotes {
		r.Notes = append(r.Notes, fmt.Sprintf("rule %d: %s", rule, why))
	}
}

// xrayRouting reads the routing of the first config that has rules.
func xrayRouting(configs []fields) *Routing {
	for _, cfg := range configs {
		raw := cfg.sub("routing")
		rules := raw.list("rules")
		if len(rules) == 0 {
			continue
		}
		out := &Routing{Strategy: strings.ToLower(strings.TrimSpace(raw.str("domainStrategy")))}
		switch out.Strategy {
		case "asis", "ipifnonmatch", "ipondemand":
		default:
			out.Strategy = "asis"
		}
		classes := xrayOutboundClasses(cfg)
		for _, b := range raw.list("balancers") {
			if tag := b.str("tag"); tag != "" {
				classes[tag] = RouteProxy
			}
		}
		items := 0
		for i, r := range rules {
			if len(out.Rules) >= maxRoutingRules || items >= maxRoutingItems {
				out.skip(i+1, "too many rules")
				continue
			}
			rule, dropped, why := xrayRule(r, classes)
			if why != "" {
				out.skip(i+1, why)
				continue
			}
			out.SkippedItems += dropped
			items += len(rule.Domains) + len(rule.IPs)
			out.Rules = append(out.Rules, rule)
		}
		out.DNS, out.SkippedDNS = xrayDNS(cfg.sub("dns"))
		return out
	}
	return nil
}

// xrayOutboundClasses tells what each outbound tag of cfg means: through
// the VPN (a server), around it (freedom) or nowhere (blackhole).
func xrayOutboundClasses(cfg fields) map[string]string {
	out := map[string]string{}
	for _, o := range cfg.list("outbounds") {
		tag := o.str("tag")
		if tag == "" {
			continue
		}
		switch p := strings.ToLower(o.str("protocol")); p {
		case "freedom", "direct":
			out[tag] = RouteDirect
		case "blackhole", "block":
			out[tag] = RouteBlock
		case "dns", "loopback":
		default:
			out[tag] = RouteProxy
		}
	}
	return out
}

// xrayRule converts one rule: the rule, how many of its entries were
// dropped, and why the whole rule cannot be used, if so. A condition that
// CoreShift cannot read must not be left out of a rule that stays (the
// rule would match more); an entry of a list of alternatives can be.
func xrayRule(r fields, classes map[string]string) (rule RoutingRule, dropped int, why string) {
	if t := r.str("type"); t != "" && !strings.EqualFold(t, "field") {
		return rule, 0, "not a field rule"
	}
	for _, k := range []string{"source", "sourcePort", "user", "vlessRoute", "localIP", "localPort", "process", "attrs", "webhook"} {
		if _, has := r[k]; has && !emptyValue(r[k]) {
			return rule, 0, k + " matcher"
		}
	}
	switch tag := r.str("outboundTag"); {
	case r.str("balancerTag") != "":
		rule.Action = RouteProxy
	case tag == "":
		return rule, 0, "no outbound"
	case classes[tag] != "":
		rule.Action = classes[tag]
	default:
		switch strings.ToLower(tag) {
		case "proxy":
			rule.Action = RouteProxy
		case "direct":
			rule.Action = RouteDirect
		case "block", "blocked":
			rule.Action = RouteBlock
		default:
			return rule, 0, "unknown outbound"
		}
	}
	domains, ips := r.strs("domain"), r.strs("ip")
	if len(domains) == 0 {
		domains = r.strs("domains")
	}
	for _, d := range domains {
		if m, ok := xrayDomain(d); ok {
			rule.Domains = append(rule.Domains, m)
		} else {
			dropped++
		}
	}
	for _, ip := range ips {
		if m, ok := xrayIP(ip); ok {
			rule.IPs = append(rule.IPs, m)
		} else {
			dropped++
		}
	}
	if len(domains) > 0 && len(rule.Domains) == 0 {
		return rule, 0, "no usable domain matcher"
	}
	if len(ips) > 0 && len(rule.IPs) == 0 {
		return rule, 0, "no usable address matcher"
	}
	if p := strings.TrimSpace(r.str("port")); p != "" {
		if rule.Port = normalPorts(p); rule.Port == "" {
			return rule, 0, "port matcher"
		}
	}
	if n := r.strs("network"); len(n) > 0 {
		for _, v := range n {
			switch v = strings.ToLower(strings.TrimSpace(v)); v {
			case "tcp", "udp":
				rule.Network = append(rule.Network, v)
			default:
				return rule, 0, "network matcher"
			}
		}
		if len(rule.Network) == 2 {
			rule.Network = nil // both: every connection
		}
	}
	for _, p := range r.strs("protocol") {
		switch p = strings.ToLower(strings.TrimSpace(p)); p {
		case "http", "tls", "bittorrent", "quic":
			rule.Protocol = append(rule.Protocol, p)
		default:
			return rule, 0, "protocol matcher"
		}
	}
	// inboundTag is ignored: CoreShift has one entrance. A rule left with
	// no condition is Xray's catch-all; the TUN layer ends the list there.
	return rule, dropped, ""
}

func emptyValue(v any) bool {
	switch x := v.(type) {
	case nil:
		return true
	case string:
		return strings.TrimSpace(x) == ""
	case []any:
		return len(x) == 0
	case map[string]any:
		return len(x) == 0
	}
	return false
}

// xrayDomain normalises one entry of a rule's domain list. A plain name is
// a substring in Xray, so it is a keyword here.
func xrayDomain(s string) (string, bool) {
	s = strings.TrimSpace(s)
	if s == "" || len(s) > maxRoutingItemLn {
		return "", false
	}
	kind, value, has := strings.Cut(s, ":")
	if !has {
		return "keyword:" + strings.ToLower(s), true
	}
	value = strings.TrimSpace(value)
	switch strings.ToLower(kind) {
	case "domain", "full", "keyword":
		if value == "" {
			return "", false
		}
		return strings.ToLower(kind) + ":" + strings.ToLower(value), true
	case "regexp":
		if _, err := regexp.Compile(value); err != nil || value == "" {
			return "", false
		}
		return "regexp:" + value, true
	case "geosite":
		// Categories with attributes ("cn@ads") and the negated ones need
		// the base's own attribute lists.
		if value == "" || strings.ContainsAny(value, "@!&") {
			return "", false
		}
		return "geosite:" + strings.ToLower(value), true
	}
	return "", false // ext:file:tag and the rest need files of the panel's
}

// xrayIP normalises one entry of a rule's address list.
func xrayIP(s string) (string, bool) {
	s = strings.TrimSpace(s)
	if s == "" || len(s) > maxRoutingItemLn {
		return "", false
	}
	if kind, value, has := strings.Cut(s, ":"); has && strings.EqualFold(kind, "geoip") {
		if value == "" || strings.ContainsAny(value, "!@&") {
			return "", false
		}
		return "geoip:" + strings.ToLower(value), true
	}
	if p, err := netip.ParsePrefix(s); err == nil {
		return p.Masked().String(), true
	}
	if a, err := netip.ParseAddr(s); err == nil {
		return netip.PrefixFrom(a, a.BitLen()).String(), true
	}
	return "", false
}

// normalPorts reads "53,443,1000-2000", or a number, and returns it in the
// same form; "" for what it cannot read.
func normalPorts(s string) string {
	var out []string
	for _, part := range strings.Split(s, ",") {
		part = strings.TrimSpace(part)
		lo, hi, isRange := strings.Cut(part, "-")
		a, err := strconv.Atoi(strings.TrimSpace(lo))
		if err != nil || a < 0 || a > 65535 {
			return ""
		}
		if !isRange {
			out = append(out, strconv.Itoa(a))
			continue
		}
		b, err := strconv.Atoi(strings.TrimSpace(hi))
		if err != nil || b < a || b > 65535 {
			return ""
		}
		out = append(out, fmt.Sprintf("%d-%d", a, b))
	}
	return strings.Join(out, ",")
}

// xrayDNS reads the servers of the config's "dns": each an address, or an
// object with the names it is for and the addresses it must answer with.
func xrayDNS(dns fields) (out []RoutingDNS, skipped int) {
	raw, _ := dns["servers"].([]any)
	for _, e := range raw {
		var s RoutingDNS
		switch v := e.(type) {
		case string:
			s.Address = strings.TrimSpace(v)
		case map[string]any:
			f := fields(v)
			s.Address = strings.TrimSpace(f.str("address"))
			for _, d := range f.strs("domains") {
				if m, ok := xrayDomain(d); ok {
					s.Domains = append(s.Domains, m)
				}
			}
			for _, ip := range f.strs("expectIPs") {
				if m, ok := xrayIP(ip); ok {
					s.ExpectIPs = append(s.ExpectIPs, m)
				}
			}
			if len(f.strs("expectIPs")) > len(s.ExpectIPs) || len(f.strs("domains")) > len(s.Domains) {
				skipped++
			}
		}
		if s.Address == "" || len(s.Address) > maxRoutingItemLn || len(out) >= maxRoutingDNS {
			skipped++
			continue
		}
		out = append(out, s)
	}
	return out, skipped
}
