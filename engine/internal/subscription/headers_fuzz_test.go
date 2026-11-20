package subscription

import (
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"
	"unicode"
	"unicode/utf8"
)

// FuzzHeaders: the panel's headers reach the app's screen. Whatever they
// hold, the title is one line of visible text, the announcement visible
// text and line breaks, both within their length, the links absolute ones
// of the schemes the app opens, the refresh interval within 30 days. Run
// with: go test ./internal/subscription -fuzz FuzzHeaders
func FuzzHeaders(f *testing.F) {
	f.Add("upload=1; download=2; total=3; expire=1798675200000", "BASE64:"+std64("line1\nline2\x00‮evil"), "attachment; filename=\"a‮b.txt\"",
		"99999999999", "https://t.me/x", "javascript:alert(1)", "base64:"+std64("Сервер\r\n\r\n\r\nна обслуживании\t!"), "https://example.com/news")
	f.Add("expire=1e300;total=-5;upload=NaN", "", "", "-1", "mailto:a@b.c", "tg://resolve?domain=x", "  ", "file:///etc/passwd")
	f.Add("", "​⁦x⁩  y", "", "1", "https://user:pw@evil.com", "https:///nohost", strings.Repeat("я", 1200), "HTTPS://EXAMPLE.COM")
	f.Fuzz(func(t *testing.T, userinfo, title, disposition, interval, support, web, announce, announceURL string) {
		h := http.Header{}
		h.Set("Subscription-Userinfo", userinfo)
		h.Set("Profile-Title", title)
		h.Set("Content-Disposition", disposition)
		h.Set("Profile-Update-Interval", interval)
		h.Set("Support-Url", support)
		h.Set("Profile-Web-Page-Url", web)
		h.Set("Announce", announce)
		h.Set("Announce-Url", announceURL)
		info := parseInfo(h)

		visible := func(what, s string, limit int, breaks bool) {
			if !utf8.ValidString(s) {
				t.Fatalf("%s is not UTF-8: %q", what, s)
			}
			if n := utf8.RuneCountInString(s); n > limit {
				t.Fatalf("%s has %d characters, over %d", what, n, limit)
			}
			if s != strings.TrimSpace(s) {
				t.Fatalf("%s has blank edges: %q", what, s)
			}
			for _, r := range s {
				if r == '\n' && breaks {
					continue
				}
				if unicode.IsControl(r) || unicode.Is(unicode.Cf, r) {
					t.Fatalf("%s carries %U: %q", what, r, s)
				}
			}
		}
		visible("title", info.Title, maxTitle, false)
		visible("announcement", info.Announce, maxAnnounce, true)
		if strings.Contains(info.Announce, "\n\n\n") {
			t.Fatalf("announcement keeps runs of blank lines: %q", info.Announce)
		}

		link := func(what, s string, schemes ...string) {
			if s == "" {
				return
			}
			u, err := url.Parse(s)
			if err != nil || len(s) > maxLink || strings.ContainsFunc(s, func(r rune) bool { return unicode.IsSpace(r) || unicode.IsControl(r) }) {
				t.Fatalf("%s %q let through", what, s)
			}
			for _, sc := range schemes {
				if strings.EqualFold(u.Scheme, sc) {
					return
				}
			}
			t.Fatalf("%s %q: scheme %q", what, s, u.Scheme)
		}
		link("support link", info.SupportURL, "http", "https", "tg", "mailto")
		link("web page", info.WebPageURL, "http", "https", "tg")
		link("announcement link", info.AnnounceURL, "http", "https")
		if info.Announce == "" && info.AnnounceURL != "" {
			t.Fatalf("a link with no announcement: %q", info.AnnounceURL)
		}
		if info.UpdateInterval < 0 || info.UpdateInterval > maxUpdateHours*time.Hour {
			t.Fatalf("refresh every %v", info.UpdateInterval)
		}
		if !info.Expire.IsZero() && info.Expire.Before(time.Unix(0, 0)) {
			t.Fatalf("expires %v", info.Expire)
		}
	})
}
