// Package cryptsvc is the small service behind coreshift-crypt: it gives the
// users of a Remnawave panel a page and an API that make coreshift://crypt/…
// links out of their subscription links.
//
// The service holds no data and no secret of CoreShift: it encrypts with the
// PUBLIC key of CoreShift (the file recipients.txt is a copy of
// packaging/link-recipients.txt, a test keeps the two equal). Nothing about
// a subscription is written to a log: no URL, no short UUID, no token.
package cryptsvc

import (
	"bufio"
	_ "embed"
	"errors"
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"time"

	"coreshift/engine/internal/linkkey"
)

//go:embed recipients.txt
var embeddedRecipients string

// Config is read from the environment by LoadConfig.
type Config struct {
	Listen       string   // CRYPT_LISTEN, default :8080
	PanelURL     string   // CRYPT_PANEL_URL, base URL of the panel API, no trailing slash
	PanelToken   string   // CRYPT_PANEL_TOKEN, API token of the panel
	BotToken     string   // CRYPT_BOT_TOKEN; empty switches /api/encrypt off
	SubPrefixes  []string // CRYPT_SUB_PREFIXES, allowed starts of subscription URLs, each ends with /
	Recipient    string   // CRYPT_RECIPIENT, public key of CoreShift; default: the embedded age1…
	RatePerMin   int      // CRYPT_RATE_PER_MIN, requests per minute from one address
	RateBurst    int      // CRYPT_RATE_BURST
	TrustProxy   bool     // CRYPT_TRUST_PROXY: take the client address from X-Real-IP / X-Forwarded-For
	PanelTimeout time.Duration
}

// EmbeddedRecipients returns the public keys built into the service, the
// classic age1… first.
func EmbeddedRecipients() []string {
	var out []string
	sc := bufio.NewScanner(strings.NewReader(embeddedRecipients))
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		out = append(out, line)
	}
	return out
}

func defaultRecipient() (string, error) {
	for _, r := range EmbeddedRecipients() {
		if strings.HasPrefix(r, "age1") && !strings.HasPrefix(r, "age1pq1") {
			return r, nil
		}
	}
	return "", errors.New("no classic age1 key among the embedded recipients")
}

// LoadConfig reads and checks the configuration. The error lists every
// problem at once, so that one start-up shows them all.
func LoadConfig(getenv func(string) string) (Config, error) {
	var problems []string
	bad := func(format string, a ...any) { problems = append(problems, fmt.Sprintf(format, a...)) }
	get := func(k string) string { return strings.TrimSpace(getenv(k)) }

	c := Config{
		Listen:       get("CRYPT_LISTEN"),
		PanelURL:     strings.TrimRight(get("CRYPT_PANEL_URL"), "/"),
		PanelToken:   get("CRYPT_PANEL_TOKEN"),
		BotToken:     get("CRYPT_BOT_TOKEN"),
		Recipient:    get("CRYPT_RECIPIENT"),
		RatePerMin:   30,
		RateBurst:    10,
		PanelTimeout: 8 * time.Second,
	}
	if c.Listen == "" {
		c.Listen = ":8080"
	}

	if c.PanelURL == "" {
		bad("CRYPT_PANEL_URL is not set (the base address of the panel API, for example http://remnawave:3000)")
	} else if u, err := url.Parse(c.PanelURL); err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		bad("CRYPT_PANEL_URL must be an http:// or https:// address without a login, query or fragment")
	}
	if c.PanelToken == "" {
		bad("CRYPT_PANEL_TOKEN is not set (an API token created in the panel under Settings, API tokens)")
	}
	if c.BotToken != "" && len(c.BotToken) < 24 {
		bad("CRYPT_BOT_TOKEN is shorter than 24 characters; make a long random one, for example openssl rand -hex 24")
	}
	if raw := get("CRYPT_SUB_PREFIXES"); raw != "" {
		for _, p := range strings.Split(raw, ",") {
			p = strings.TrimSpace(p)
			if p == "" {
				continue
			}
			if !strings.HasSuffix(p, "/") {
				p += "/"
			}
			u, err := url.Parse(p)
			if err != nil || u.Scheme != "https" && u.Scheme != "http" || u.Host == "" || u.User != nil {
				bad("CRYPT_SUB_PREFIXES: %q is not an http(s) address", p)
				continue
			}
			c.SubPrefixes = append(c.SubPrefixes, p)
		}
	}
	if c.BotToken != "" && len(c.SubPrefixes) == 0 {
		bad("CRYPT_SUB_PREFIXES is not set: with CRYPT_BOT_TOKEN the API needs the allowed starts of subscription URLs, for example https://sub.example/")
	}

	if c.Recipient == "" {
		r, err := defaultRecipient()
		if err != nil {
			bad("%v", err)
		}
		c.Recipient = r
	} else if _, err := linkkey.ParseRecipient(c.Recipient); err != nil {
		bad("CRYPT_RECIPIENT is not a public key of age (age1… or age1pq1…)")
	}

	num := func(key string, dst *int) {
		if v := get(key); v != "" {
			n, err := strconv.Atoi(v)
			if err != nil || n < 1 || n > 100000 {
				bad("%s must be a number from 1 to 100000", key)
				return
			}
			*dst = n
		}
	}
	num("CRYPT_RATE_PER_MIN", &c.RatePerMin)
	num("CRYPT_RATE_BURST", &c.RateBurst)
	if v := get("CRYPT_TRUST_PROXY"); v != "" {
		b, err := strconv.ParseBool(v)
		if err != nil {
			bad("CRYPT_TRUST_PROXY must be true or false")
		}
		c.TrustProxy = b
	}

	if len(problems) > 0 {
		return Config{}, errors.New("configuration error:\n  - " + strings.Join(problems, "\n  - "))
	}
	return c, nil
}
