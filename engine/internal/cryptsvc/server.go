package cryptsvc

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	"coreshift/engine/internal/linkkey"
)

// Server is the handler of the service.
type Server struct {
	cfg   Config
	users Lookup
	log   *slog.Logger
	lim   *limiter
	now   func() time.Time
}

// NewServer makes the server. log gets no URL, UUID or token, only the fixed
// route, the status and the time.
func NewServer(cfg Config, users Lookup, log *slog.Logger) *Server {
	s := &Server{cfg: cfg, users: users, log: log, now: time.Now}
	s.lim = newLimiter(cfg.RatePerMin, cfg.RateBurst, func() time.Time { return s.now() })
	return s
}

// Handler returns the routes.
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		io.WriteString(w, "ok\n")
	})
	mux.HandleFunc("GET /cs/{short}", s.limited(s.page))
	mux.HandleFunc("GET /cs", s.limited(s.page))
	mux.HandleFunc("POST /api/encrypt", s.limited(s.encrypt))
	return s.logged(mux)
}

// statusWriter notes the status for the log.
type statusWriter struct {
	http.ResponseWriter
	status int
}

func (w *statusWriter) WriteHeader(c int) {
	w.status = c
	w.ResponseWriter.WriteHeader(c)
}

// logged writes one line per request: the route pattern (never the path),
// the status and the time. The query, the path values, the address and the
// headers stay out.
func (s *Server) logged(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := s.now()
		sw := &statusWriter{ResponseWriter: w, status: http.StatusOK}
		next.ServeHTTP(sw, r)
		route := r.Pattern
		if route == "" {
			route = "(no route)"
		}
		s.log.Log(r.Context(), slog.LevelInfo, "request", "route", route, "status", sw.status, "ms", s.now().Sub(start).Milliseconds())
	})
}

func (s *Server) clientIP(r *http.Request) string {
	if s.cfg.TrustProxy {
		if v := strings.TrimSpace(r.Header.Get("X-Real-IP")); v != "" {
			return v
		}
		if v := r.Header.Get("X-Forwarded-For"); v != "" {
			parts := strings.Split(v, ",")
			return strings.TrimSpace(parts[len(parts)-1])
		}
	}
	h, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return h
}

func (s *Server) limited(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		ip := s.clientIP(r)
		// IPv6 clients are limited by their /64.
		if a := net.ParseIP(ip); a != nil && a.To4() == nil {
			ip = a.Mask(net.CIDRMask(64, 128)).String()
		}
		if !s.lim.allow(ip) {
			w.Header().Set("Retry-After", "30")
			w.Header().Set("Cache-Control", "no-store")
			http.Error(w, "too many requests", http.StatusTooManyRequests)
			return
		}
		next(w, r)
	}
}

func securityHeaders(w http.ResponseWriter, csp string) {
	h := w.Header()
	h.Set("Cache-Control", "no-store")
	h.Set("Pragma", "no-cache")
	h.Set("Referrer-Policy", "no-referrer")
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("X-Frame-Options", "DENY")
	h.Set("Content-Security-Policy", csp)
	h.Set("Cross-Origin-Opener-Policy", "same-origin")
	h.Set("Permissions-Policy", "camera=(), microphone=(), geolocation=()")
	h.Set("X-Robots-Tag", "noindex, nofollow")
}

// shortFromRequest takes the short UUID from /cs/{short} or from
// /cs?u=<the link of the subscription page>, whose last path segment is the
// short UUID (the Remnawave page puts {{SUBSCRIPTION_LINK}} there).
func shortFromRequest(r *http.Request) string {
	if v := r.PathValue("short"); v != "" {
		return v
	}
	u, err := url.Parse(r.URL.Query().Get("u"))
	if err != nil {
		return ""
	}
	segs := strings.Split(strings.Trim(u.Path, "/"), "/")
	return segs[len(segs)-1]
}

func (s *Server) lookup(ctx context.Context, short string) (User, error) {
	if !ValidShortUUID(short) {
		return User{}, ErrNotFound
	}
	ctx, cancel := context.WithTimeout(ctx, s.cfg.PanelTimeout)
	defer cancel()
	u, err := s.users.UserByShortUUID(ctx, short)
	if err == nil && !u.Active {
		err = ErrNotFound
	}
	return u, err
}

func (s *Server) page(w http.ResponseWriter, r *http.Request) {
	lang := pickLang(r.Header.Get("Accept-Language"))
	u, err := s.lookup(r.Context(), shortFromRequest(r))
	if err != nil {
		// Inactive, unknown and malformed look the same. A panel that does
		// not answer says nothing about the user either.
		status := http.StatusNotFound
		if errors.Is(err, ErrUnavailable) {
			status = http.StatusServiceUnavailable
			s.log.Warn("panel did not answer")
		}
		renderNeutral(w, lang, status)
		return
	}
	link, err := linkkey.MakeLink(u.SubscriptionURL, s.cfg.Recipient)
	if err != nil {
		s.log.Error("could not make a link")
		renderNeutral(w, lang, http.StatusServiceUnavailable)
		return
	}
	renderPage(w, lang, link)
}

type encryptRequest struct {
	URL       string `json:"url"`
	ShortUUID string `json:"shortUuid"`
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(code)
	json.NewEncoder(w).Encode(v)
}

func (s *Server) authorized(r *http.Request) bool {
	if s.cfg.BotToken == "" {
		return false
	}
	h := r.Header.Get("Authorization")
	const p = "Bearer "
	if len(h) < len(p) || !strings.EqualFold(h[:len(p)], p) {
		return false
	}
	// Digests, so that the length of the token is not told by the time.
	got := sha256.Sum256([]byte(strings.TrimSpace(h[len(p):])))
	want := sha256.Sum256([]byte(s.cfg.BotToken))
	return subtle.ConstantTimeCompare(got[:], want[:]) == 1
}

func (s *Server) allowedURL(raw string) bool {
	if len(raw) > 2048 || strings.ContainsAny(raw, " \t\r\n\\") {
		return false
	}
	for _, p := range s.cfg.SubPrefixes {
		if len(raw) > len(p) && strings.HasPrefix(raw, p) {
			return true
		}
	}
	return false
}

func (s *Server) encrypt(w http.ResponseWriter, r *http.Request) {
	if s.cfg.BotToken == "" {
		http.NotFound(w, r)
		return
	}
	if !s.authorized(r) {
		w.Header().Set("WWW-Authenticate", `Bearer realm="coreshift-crypt"`)
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "unauthorized"})
		return
	}
	var req encryptRequest
	if err := json.NewDecoder(io.LimitReader(r.Body, 8192)).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "the body is {\"url\":\"…\"} or {\"shortUuid\":\"…\"}"})
		return
	}
	req.URL = strings.TrimSpace(req.URL)
	req.ShortUUID = strings.TrimSpace(req.ShortUUID)
	if (req.URL == "") == (req.ShortUUID == "") {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "give exactly one of url and shortUuid"})
		return
	}
	target := req.URL
	if req.URL != "" {
		if !s.allowedURL(target) {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "the url does not start with an allowed subscription prefix"})
			return
		}
	} else {
		u, err := s.lookup(r.Context(), req.ShortUUID)
		switch {
		case errors.Is(err, ErrUnavailable):
			s.log.Warn("panel did not answer")
			writeJSON(w, http.StatusBadGateway, map[string]string{"error": "the panel did not answer"})
			return
		case err != nil:
			writeJSON(w, http.StatusNotFound, map[string]string{"error": "no active user with this short UUID"})
			return
		}
		target = u.SubscriptionURL
	}
	link, err := linkkey.MakeLink(target, s.cfg.Recipient)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "cannot make a link of this address"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"link": link})
}

func newNonce() string {
	b := make([]byte, 16)
	rand.Read(b)
	return base64.RawURLEncoding.EncodeToString(b)
}
