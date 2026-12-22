package subscription

import (
	"context"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"net/netip"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// DefaultUserAgent is sent unless the user overrides it. Panels (Marzban,
// Remnawave, 3x-ui…) pick the response format from the User-Agent; an unknown
// one gets the base64 link list, which carries every protocol we support.
// Release builds put their version in it (see service.Version).
var DefaultUserAgent = "CoreShift/0.1"

const maxBodySize = 16 << 20

// Info is the metadata panels send in response headers.
type Info struct {
	Title          string
	Upload         uint64
	Download       uint64
	Total          uint64    // 0 = unlimited
	Expire         time.Time // zero = never
	UpdateInterval time.Duration
	SupportURL     string
	WebPageURL     string
	// Announce is the provider's announcement and AnnounceURL the link
	// that goes with it (announce.go).
	Announce    string
	AnnounceURL string
}

type Fetched struct {
	Result
	Info Info
	// Sealed: the body came encrypted to CoreShift's key (sealed.go).
	Sealed bool
	// HideSettings: the provider asked that the settings stay hidden
	// (HidesSettings); asked afresh by every response.
	HideSettings bool
}

// Fetch downloads and parses a subscription, identifying this device with
// the HWID derived for the panel (Device.ForPanel). Errors never include the
// URL, because it usually carries the access token.
func Fetch(ctx context.Context, client *http.Client, rawURL, userAgent string) (Fetched, error) {
	return FetchAs(ctx, client, rawURL, userAgent, false)
}

// FetchAs is Fetch; legacyHWID sends the machine-wide HWID of earlier
// versions instead, for subscriptions added before per-panel HWIDs.
func FetchAs(ctx context.Context, client *http.Client, rawURL, userAgent string, legacyHWID bool) (Fetched, error) {
	if userAgent == "" {
		userAgent = DefaultUserAgent
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return Fetched{}, errors.New("invalid subscription URL")
	}
	req.Header.Set("User-Agent", userAgent)
	req.Header.Set("Accept", "*/*")
	ThisDevice().ForPanel(rawURL, legacyHWID).setHeaders(req.Header)
	resp, err := WithRedirectPolicy(client).Do(req)
	if err != nil {
		var ue *url.Error
		if errors.As(err, &ue) {
			err = ue.Err
		}
		return Fetched{}, fmt.Errorf("fetch subscription: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return Fetched{}, fmt.Errorf("fetch subscription: server returned %s", resp.Status)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxBodySize+1))
	if err != nil {
		return Fetched{}, fmt.Errorf("fetch subscription: %w", err)
	}
	if len(body) > maxBodySize {
		return Fetched{}, fmt.Errorf("fetch subscription: response larger than %d MB", maxBodySize>>20)
	}
	body, sealed, err := Open(body)
	if err != nil {
		return Fetched{Info: parseInfo(resp.Header), Sealed: true}, err
	}
	hide := HidesSettings(resp.Header, body)
	res, err := Parse(body)
	if err == nil {
		err = placeholdersOnly(&res)
	}
	return Fetched{Result: res, Info: parseInfo(resp.Header), Sealed: sealed, HideSettings: hide}, err
}

// maxRedirects bounds a redirect chain, the same as net/http's default.
const maxRedirects = 10

// deviceHeaders are the identifying headers Device.setHeaders sends. Go
// itself keeps them across redirects, because it only drops Authorization and
// Cookie when the host changes.
var deviceHeaders = []string{"x-hwid", "x-device-os", "x-device-model", "x-ver-os"}

// RedirectPolicy is the CheckRedirect for subscription fetches: at most
// maxRedirects hops, no step from https down to http (the access token in the
// URL and the device id would travel in clear), and no device headers for a
// host other than the one the user's URL names, which has no business knowing
// who is asking.
func RedirectPolicy(req *http.Request, via []*http.Request) error {
	if len(via) >= maxRedirects {
		return fmt.Errorf("stopped after %d redirects", maxRedirects)
	}
	prev := via[len(via)-1]
	if prev.URL.Scheme == "https" && req.URL.Scheme != "https" {
		return errors.New("refused a redirect from https to http")
	}
	if !strings.EqualFold(req.URL.Host, via[0].URL.Host) {
		for _, h := range deviceHeaders {
			req.Header.Del(h)
		}
	}
	return nil
}

// WithRedirectPolicy returns c with RedirectPolicy set, leaving c itself
// alone: the clients are shared and may be built by callers with a policy of
// their own, which is kept.
func WithRedirectPolicy(c *http.Client) *http.Client {
	if c.CheckRedirect != nil {
		return c
	}
	cp := *c
	cp.CheckRedirect = RedirectPolicy
	return &cp
}

// placeholdersOnly fails a subscription whose every server is a placeholder
// such as 0.0.0.0:1: panels send those to show a message in the node's name
// ("app not supported", "subscription expired", "device limit reached").
func placeholdersOnly(res *Result) error {
	var names []string
	for _, n := range res.Nodes {
		if !isPlaceholder(n.Server, n.Port) {
			return nil
		}
		names = append(names, strings.TrimSpace(n.Name))
	}
	res.Nodes = nil
	return fmt.Errorf("the panel sent a message instead of servers: %s", strings.Join(names, "; "))
}

func isPlaceholder(server string, port uint16) bool {
	if port <= 1 {
		return true
	}
	ip, err := netip.ParseAddr(strings.Trim(server, "[]"))
	return err == nil && (ip.IsUnspecified() || ip.IsLoopback())
}

func parseInfo(h http.Header) Info {
	var info Info
	for _, part := range strings.Split(h.Get("Subscription-Userinfo"), ";") {
		k, v, ok := strings.Cut(strings.TrimSpace(part), "=")
		if !ok {
			continue
		}
		n := parseUint(v)
		switch strings.ToLower(k) {
		case "upload":
			info.Upload = n
		case "download":
			info.Download = n
		case "total":
			info.Total = n
		case "expire":
			if n > 1e12 {
				n /= 1000 // milliseconds, as some hand-made panels send
			}
			if n > 0 && n < 1e12 {
				info.Expire = time.Unix(int64(n), 0)
			}
		}
	}
	info.Title = decodeTitle(h.Get("Profile-Title"))
	if info.Title == "" {
		if _, params, err := mime.ParseMediaType(h.Get("Content-Disposition")); err == nil {
			info.Title = cleanTitle(params["filename"])
		}
	}
	if hours, err := strconv.Atoi(strings.TrimSpace(h.Get("Profile-Update-Interval"))); err == nil && hours > 0 {
		info.UpdateInterval = time.Duration(min(hours, maxUpdateHours)) * time.Hour
	}
	// The app opens the links: web, Telegram and mail ones only.
	info.SupportURL = cleanLink(h.Get("Support-Url"), "http", "https", "tg", "mailto")
	info.WebPageURL = cleanLink(h.Get("Profile-Web-Page-Url"), "http", "https", "tg")
	info.Announce, info.AnnounceURL = parseAnnounce(h)
	return info
}

// parseUint accepts integers and the floats some panels emit ("1.5e+10").
func parseUint(s string) uint64 {
	s = strings.TrimSpace(s)
	if n, err := strconv.ParseUint(s, 10, 64); err == nil {
		return n
	}
	if f, err := strconv.ParseFloat(s, 64); err == nil && f > 0 {
		return uint64(f)
	}
	return 0
}

// maxUpdateHours caps the refresh interval a panel asks for: 30 days. A
// larger one is a mistake, and a huge one overflowed into a negative
// interval.
const maxUpdateHours = 30 * 24

// maxTitle is how many characters of a subscription's title are kept.
const maxTitle = 100

// decodeTitle handles the "base64:…" form panels use for non-ASCII titles.
func decodeTitle(s string) string {
	s = strings.TrimSpace(s)
	if enc, ok := cutPrefixFold(s, "base64:"); ok {
		if b, err := decodeBase64(enc); err == nil {
			s = string(b)
		}
	}
	return cleanTitle(s)
}

// cleanTitle makes a title one line of visible text, as the app shows it.
func cleanTitle(s string) string {
	return strings.Join(strings.Fields(cleanText(s, maxTitle)), " ")
}
