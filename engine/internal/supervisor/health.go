package supervisor

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"coreshift/engine/internal/core"
)

// healthFallbacks are checked alongside Health.URL: services of different
// companies, so one being unreachable through a server, or blocked on the
// way, does not make a working connection look broken. Each answers 204 or
// 200 with a tiny body.
var healthFallbacks = []string{
	"http://cp.cloudflare.com/generate_204",
	"http://www.gstatic.com/generate_204",
	"http://captive.apple.com/hotspot-detect.html",
}

// healthURLs returns primary, then the fallbacks it is not already one of.
func healthURLs(primary string) []string {
	urls := []string{primary}
	for _, u := range healthFallbacks {
		if !slices.Contains(urls, u) {
			urls = append(urls, u)
		}
	}
	return urls
}

// healthFallbackAfter is how long Health.URL has to answer before the
// fallbacks are asked too. A working connection then costs one request per
// check rather than one per address: each is a connection to the server
// and, on a phone, wakes its radio.
var healthFallbackAfter = time.Second

// checkHealth fetches Health.URL through the core's keyed inbound, and the
// fallbacks too once it failed or is slow to answer (healthFallbackAfter);
// it succeeds as soon as one answers. The target host name is sent to the
// proxy unresolved, so this exercises the whole path to the server, not
// just the local port. The latency is the first answer's; when none
// answers, the error names every address and why it failed.
func checkHealth(ctx context.Context, socks *url.URL, h Health) (time.Duration, error) {
	ctx, cancel := context.WithTimeout(ctx, h.Timeout)
	defer cancel()
	urls := healthURLs(h.URL)
	type result struct {
		i   int
		lat time.Duration
		err error
	}
	results := make(chan result, len(urls))
	started := 0
	startNext := func(n int) {
		for ; started < min(n, len(urls)); started++ {
			u, i := urls[started], started
			go func() {
				lat, err := fetchThrough(ctx, socks, u)
				results <- result{i, lat, err}
			}()
		}
	}
	startNext(1)
	slow := time.NewTimer(healthFallbackAfter)
	defer slow.Stop()
	errs := make([]error, len(urls))
	for range urls {
		var r result
		for {
			select {
			case <-slow.C:
				startNext(len(urls))
				continue
			case r = <-results:
			}
			break
		}
		if r.err != nil {
			errs[r.i] = r.err
			startNext(len(urls)) // no use waiting for the rest
			continue
		}
		if h.MaxLatency > 0 && r.lat > h.MaxLatency {
			return r.lat, fmt.Errorf("latency %s above %s", r.lat.Round(time.Millisecond), h.MaxLatency)
		}
		return r.lat, nil
	}
	return 0, probesFailed(urls, errs)
}

// probesFailed is one error for all the addresses checked, in order:
// "cp.cloudflare.com: timeout; www.gstatic.com: EOF; …". It unwraps to the
// first, Health.URL's.
func probesFailed(urls []string, errs []error) error {
	parts := make([]string, len(urls))
	for i, u := range urls {
		host := u
		if pu, err := url.Parse(u); err == nil && pu.Host != "" {
			host = pu.Host
		}
		parts[i] = host + ": " + shortProbeError(errs[i])
	}
	return &probeError{text: strings.Join(parts, "; "), first: errs[0]}
}

type probeError struct {
	text  string
	first error
}

func (e *probeError) Error() string { return e.text }
func (e *probeError) Unwrap() error { return e.first }

// shortProbeError drops what Go's HTTP client repeats on every error: the
// method and the address, already named before it.
func shortProbeError(err error) string {
	if err == nil {
		return "no answer"
	}
	var ue *url.Error
	if errors.As(err, &ue) {
		err = ue.Err
	}
	return err.Error()
}

// delayThrough measures the delay through the proxy as Happ and v2rayNG
// report it: a first request sets up the connection to the server (TCP,
// TLS, the protocol's handshake), and a second one over it is timed. A
// fresh connection would add several round trips of setup to each result,
// reading as a much slower server than a ping shows. When the second
// request fails, the first one's time is the result.
func delayThrough(ctx context.Context, socks *url.URL, u string, timeout time.Duration) (time.Duration, error) {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	tr := &http.Transport{}
	core.SetProxy(tr, socks)
	defer tr.CloseIdleConnections()
	client := &http.Client{
		Transport:     tr,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	get := func() (time.Duration, error) {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
		if err != nil {
			return 0, err
		}
		start := time.Now()
		resp, err := client.Do(req)
		if err != nil {
			return 0, err
		}
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 64<<10))
		resp.Body.Close()
		lat := time.Since(start)
		if resp.StatusCode != http.StatusNoContent && resp.StatusCode != http.StatusOK {
			return lat, fmt.Errorf("unexpected response %s", resp.Status)
		}
		return lat, nil
	}
	first, err := get()
	if err != nil {
		return 0, err
	}
	if second, err := get(); err == nil {
		return second, nil
	}
	return first, nil
}

// fetchThrough requests u through the SOCKS proxy socks (a URL with the
// inbound's credentials) and times it.
func fetchThrough(ctx context.Context, socks *url.URL, u string) (time.Duration, error) {
	tr := &http.Transport{DisableKeepAlives: true}
	core.SetProxy(tr, socks)
	defer tr.CloseIdleConnections()
	client := &http.Client{
		Transport:     tr,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return 0, err
	}
	start := time.Now()
	resp, err := client.Do(req)
	if err != nil {
		return 0, err
	}
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 64<<10))
	resp.Body.Close()
	lat := time.Since(start)
	if resp.StatusCode != http.StatusNoContent && resp.StatusCode != http.StatusOK {
		return lat, fmt.Errorf("unexpected response %s", resp.Status)
	}
	return lat, nil
}
