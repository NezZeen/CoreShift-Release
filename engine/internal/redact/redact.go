// Package redact hides secrets in lines meant for people: the journal's
// event stream, the service's log file and what the app copies for
// support. The app has the same rules in Dart (app/lib/state/redact.dart);
// both are tested against testdata/probes.tsv.
//
// What stays is what explains a failure: the server's host and port, the
// sites and addresses a connection went to, the cores' words. What goes:
//
//   - a link's user part, path, query and fragment: «vless://…@host:443»,
//     «https://panel.example.com/…»; a link whose host is not readable
//     (vmess://<base64>) keeps only its scheme;
//   - a link without a scheme whose path carries a token
//     («panel.example.com/api/sub/<token>» → «panel.example.com/…»);
//   - UUIDs, with dashes or without (32 hex digits): «<uuid>»;
//   - the values of password=, auth=, obfs-password=, private_key, psk,
//     token, uuid, id, pbk, sid and their kin, as key=value, key: value and
//     "key": "value"; «public key X», «short id X» in words;
//   - WireGuard keys standing alone (43 base64 characters and "=");
//   - e-mail addresses.
//
// Sites hides the names of sites besides, for a log that must not keep
// the user's browsing.
package redact

import (
	"regexp"
	"strings"
)

// Hidden replaces a secret value.
const Hidden = "<hidden>"

// String is s without the secrets it carries.
func String(s string) string {
	if len(s) < 8 {
		return s
	}
	s = urlRE.ReplaceAllStringFunc(s, link)
	s = pathTokenRE.ReplaceAllStringFunc(s, schemelessPath)
	s = jsonKeyRE.ReplaceAllString(s, `"$1"$2"`+Hidden+`"`)
	s = kvRE.ReplaceAllString(s, "${1}${2}"+Hidden)
	s = yamlKeyRE.ReplaceAllString(s, "${1}${2}"+Hidden)
	s = proseKeyRE.ReplaceAllStringFunc(s, prose)
	s = uuidRE.ReplaceAllString(s, "<uuid>")
	s = hex32RE.ReplaceAllString(s, "${1}<uuid>")
	s = wgKeyRE.ReplaceAllString(s, "${1}<key>")
	s = emailRE.ReplaceAllString(s, "<email>")
	return s
}

const keys = `password|passwd|pass|pwd|auth|auth[_-]str|obfs[_-]password|private[_-]?key|pre[_-]?shared[_-]?key|psk|token|access[_-]token|secret|uuid|id|pbk|public[_-]?key|sid|short[_-]?id`

var (
	// A link: its scheme, then anything to a space, quote or bracket.
	urlRE = regexp.MustCompile(`\b[a-zA-Z][a-zA-Z0-9+.-]{1,15}://[^\s"'<>)]+`)
	// host[:port] of a link: a name with a dot, an IPv4 or [IPv6] address.
	hostPortRE = regexp.MustCompile(`^(?:[A-Za-z0-9](?:[A-Za-z0-9-]*[A-Za-z0-9])?(?:\.[A-Za-z0-9](?:[A-Za-z0-9-]*[A-Za-z0-9])?)*\.[A-Za-z]{2,}|localhost|\d{1,3}(?:\.\d{1,3}){3}|\[[0-9A-Fa-f:.]+\])(?::\d{1,5})?$`)
	// A host without a scheme and the path after it.
	pathTokenRE = regexp.MustCompile(`\b(?:[A-Za-z0-9-]+\.)+[A-Za-z]{2,}(?::\d{1,5})?(?:/[^\s"'<>)\]/]*)+`)
	jsonKeyRE   = regexp.MustCompile(`(?i)"(` + keys + `)"(\s*:\s*)"[^"]*"`)
	kvRE        = regexp.MustCompile(`(?i)(\b(?:` + keys + `))(\s*=\s*)(?:"[^"]*"|'[^']*'|[^\s&,;"')\]]+)`)
	yamlKeyRE   = regexp.MustCompile(`(?i)(\b(?:password|passwd|private[_-]key|pre[_-]shared[_-]key|auth[_-]str|obfs[_-]password|psk|public[_-]key|short[_-]id))(:\s+)[^\s,;"'}]+`)
	proseKeyRE  = regexp.MustCompile(`(?i)\b(public key|private key|short id|pre-shared key|preshared key)\s+[^\s,;"']+`)
	uuidRE      = regexp.MustCompile(`\b[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}\b`)
	hex32RE     = regexp.MustCompile(`(^|[^0-9A-Za-z_])[0-9a-fA-F]{32}\b`)
	wgKeyRE     = regexp.MustCompile(`(^|[^A-Za-z0-9+/])[A-Za-z0-9+/]{43}=`)
	emailRE     = regexp.MustCompile(`\b[A-Za-z0-9._%+-]+@[A-Za-z0-9-]+(?:\.[A-Za-z0-9-]+)*\.[A-Za-z]{2,}\b`)
)

// prose hides the value after «public key», «short id» and the like when
// it reads as one (has a digit or is long), not the word in «private key
// is invalid».
func prose(m string) string {
	i := strings.LastIndexAny(m, " \t")
	v := m[i+1:]
	if len(v) < 16 && !strings.ContainsAny(v, "0123456789") {
		return m
	}
	return m[:i] + " " + Hidden
}

// link keeps of a link its scheme and host:port.
func link(u string) string {
	// A sentence's stop after a link is not part of it.
	end := strings.TrimRight(u, ".,:;!?")
	u, stop := end, u[len(end):]
	i := strings.Index(u, "://")
	scheme, rest := u[:i], u[i+3:]
	auth, tail := rest, ""
	if j := strings.IndexAny(rest, "/?#"); j >= 0 {
		auth, tail = rest[:j], rest[j:]
	}
	user := false
	if j := strings.LastIndexByte(auth, '@'); j >= 0 {
		auth, user = auth[j+1:], true
	}
	if !hostPortRE.MatchString(auth) {
		return scheme + "://…" + stop
	}
	out := scheme + "://"
	if user {
		out += "…@"
	}
	out += auth
	if tail != "" && tail != "/" {
		out += "/…"
	}
	return out + stop
}

// schemelessPath hides the path after a host when one of its parts looks
// like a token or it is a subscription's: «panel.example.com/api/sub/X».
func schemelessPath(m string) string {
	i := strings.IndexByte(m, '/')
	host, path := m[:i], m[i:]
	if isFileName(host) {
		return m
	}
	parts := strings.Split(strings.Trim(path, "/"), "/")
	for k, p := range parts {
		if tokenLike(p) {
			return host + "/…"
		}
		switch strings.ToLower(p) {
		case "sub", "subs", "subscribe", "subscription", "subscriptions", "token", "link", "s":
			if k < len(parts)-1 {
				return host + "/…"
			}
		}
	}
	return m
}

// tokenLike is a path part that reads as a token: long, of letters and
// digits both.
func tokenLike(p string) bool {
	if len([]rune(p)) < 16 {
		return false
	}
	letters, digits := false, false
	for _, r := range p {
		switch {
		case r >= '0' && r <= '9':
			digits = true
		case r == '-' || r == '_' || r == '.' || r == '=' || r == '~' || r == '%':
		default:
			letters = true
		}
	}
	return letters && digits
}

// fileExt are endings of a name that is a file, not a site: conn.go,
// config.json, geoip.dat.
var fileExt = map[string]bool{
	"go": true, "json": true, "dat": true, "db": true, "exe": true, "yaml": true, "yml": true,
	"txt": true, "log": true, "srs": true, "mmdb": true, "dll": true, "so": true, "toml": true,
	"conf": true, "sh": true, "js": true, "html": true, "tmp": true, "bak": true, "zip": true,
	"gz": true, "tar": true, "lock": true, "pid": true, "sock": true, "dart": true, "msi": true,
}

func isFileName(host string) bool {
	if i := strings.IndexByte(host, ':'); i >= 0 {
		host = host[:i]
	}
	j := strings.LastIndexByte(host, '.')
	return j >= 0 && fileExt[strings.ToLower(host[j+1:])]
}

// Site replaces a site's name in Sites.
const Site = "<site>"

var siteRE = regexp.MustCompile(`\b(?:[a-z0-9](?:[a-z0-9-]*[a-z0-9])?\.)+[a-z]{2,24}\b`)

// Sites is s without the names of the sites in it, but those in keep
// (the server's) and file names. Addresses stay: they say less of what
// the user opened, and the server's is one of them.
func Sites(s string, keep ...string) string {
	return siteRE.ReplaceAllStringFunc(s, func(name string) string {
		if isFileName(name) {
			return name
		}
		for _, k := range keep {
			if k != "" && strings.EqualFold(k, name) {
				return name
			}
		}
		return Site
	})
}
