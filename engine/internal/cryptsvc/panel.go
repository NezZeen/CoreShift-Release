package cryptsvc

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"time"
)

var (
	// ErrNotFound: the panel has no such user.
	ErrNotFound = errors.New("user not found")
	// ErrUnavailable: the panel did not answer as it should. The error text
	// never holds the address, which has the short UUID in it.
	ErrUnavailable = errors.New("panel unavailable")
)

// shortUUIDRe is what a short UUID of Remnawave looks like, with room to
// spare; anything else never goes to the panel.
var shortUUIDRe = regexp.MustCompile(`^[A-Za-z0-9_-]{4,64}$`)

// User is what the service needs of a panel user.
type User struct {
	Active          bool
	SubscriptionURL string
}

// Lookup finds a user by short UUID.
type Lookup interface {
	UserByShortUUID(ctx context.Context, shortUUID string) (User, error)
}

// Panel talks to the API of Remnawave 3.x:
// GET /api/users/by-short-uuid/{shortUuid} with a Bearer API token answers
// {"response": {"shortUuid", "status", "subscriptionUrl", …}}; the status of
// a live user is ACTIVE (the others: DISABLED, LIMITED, EXPIRED).
type Panel struct {
	base  string
	token string
	hc    *http.Client
}

// NewPanel makes a client with a timeout; it does not follow redirects, so
// the token cannot be passed on to another address.
func NewPanel(base, token string, timeout time.Duration) *Panel {
	return &Panel{
		base:  base,
		token: token,
		hc: &http.Client{
			Timeout:       timeout,
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		},
	}
}

// ValidShortUUID reports whether s may go to the panel.
func ValidShortUUID(s string) bool { return shortUUIDRe.MatchString(s) }

// UserByShortUUID implements Lookup.
func (p *Panel) UserByShortUUID(ctx context.Context, shortUUID string) (User, error) {
	if !ValidShortUUID(shortUUID) {
		return User{}, ErrNotFound
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, p.base+"/api/users/by-short-uuid/"+url.PathEscape(shortUUID), nil)
	if err != nil {
		return User{}, ErrUnavailable
	}
	req.Header.Set("Authorization", "Bearer "+p.token)
	req.Header.Set("Accept", "application/json")
	// The panel takes requests that did not come through its HTTPS proxy
	// only if they say so (its ProxyCheck): the service sits in the same
	// network as the panel.
	req.Header.Set("X-Forwarded-For", "127.0.0.1")
	req.Header.Set("X-Forwarded-Proto", "https")
	resp, err := p.hc.Do(req)
	if err != nil {
		return User{}, ErrUnavailable
	}
	defer resp.Body.Close()
	switch {
	case resp.StatusCode == http.StatusNotFound || resp.StatusCode == http.StatusBadRequest:
		io.Copy(io.Discard, io.LimitReader(resp.Body, 1<<16))
		return User{}, ErrNotFound
	case resp.StatusCode != http.StatusOK:
		io.Copy(io.Discard, io.LimitReader(resp.Body, 1<<16))
		return User{}, ErrUnavailable
	}
	var body struct {
		Response struct {
			ShortUUID       string `json:"shortUuid"`
			Status          string `json:"status"`
			SubscriptionURL string `json:"subscriptionUrl"`
		} `json:"response"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&body); err != nil {
		return User{}, ErrUnavailable
	}
	r := body.Response
	if r.ShortUUID != "" && r.ShortUUID != shortUUID {
		return User{}, ErrNotFound
	}
	return User{Active: r.Status == "ACTIVE" && r.SubscriptionURL != "", SubscriptionURL: r.SubscriptionURL}, nil
}
