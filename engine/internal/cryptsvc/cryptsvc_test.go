package cryptsvc

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"filippo.io/age"

	"coreshift/engine/internal/linkkey"
)

const (
	subURL    = "https://sub.example/sub-token-SECRET123"
	activeID  = "AbCdEf12"
	disabled  = "Disabled1"
	botToken  = "bot-token-0123456789-abcdefghij"
	prefixSub = "https://sub.example/"
)

type fakeUsers map[string]User

func (f fakeUsers) UserByShortUUID(_ context.Context, id string) (User, error) {
	u, ok := f[id]
	if !ok {
		return User{}, ErrNotFound
	}
	return u, nil
}

// testServer: a key made in the test, a log in a buffer.
func testServer(t *testing.T, users Lookup) (*Server, *bytes.Buffer) {
	t.Helper()
	id, err := age.GenerateX25519Identity()
	if err != nil {
		t.Fatal(err)
	}
	linkkey.SetForTest(t, id.String())
	var logs bytes.Buffer
	cfg := Config{
		Recipient: id.Recipient().String(), BotToken: botToken, SubPrefixes: []string{prefixSub},
		RatePerMin: 600, RateBurst: 100, PanelTimeout: time.Second,
	}
	return NewServer(cfg, users, slog.New(slog.NewTextHandler(&logs, nil))), &logs
}

func get(h http.Handler, path string, hdr ...string) *httptest.ResponseRecorder {
	r := httptest.NewRequest("GET", path, nil)
	for i := 0; i+1 < len(hdr); i += 2 {
		r.Header.Set(hdr[i], hdr[i+1])
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

func users() fakeUsers {
	return fakeUsers{
		activeID: {Active: true, SubscriptionURL: subURL},
		disabled: {Active: false, SubscriptionURL: subURL},
	}
}

func TestPageActiveLinkDecryptsAndHidesURL(t *testing.T) {
	s, _ := testServer(t, users())
	w := get(s.Handler(), "/cs/"+activeID)
	if w.Code != 200 {
		t.Fatalf("status %d", w.Code)
	}
	body := w.Body.String()
	if strings.Contains(body, "sub-token-SECRET123") || strings.Contains(body, "sub.example") {
		t.Fatal("the subscription URL is in the page")
	}
	i := strings.Index(body, `href="coreshift://crypt/`)
	if i < 0 {
		t.Fatal("no coreshift://crypt/ link in the page")
	}
	rest := body[i+len(`href="`):]
	link := rest[:strings.Index(rest, `"`)]
	got, err := linkkey.DecryptLink(link)
	if err != nil || got != subURL {
		t.Fatalf("decrypted %q, %v", got, err)
	}
	if !strings.Contains(body, "<svg") {
		t.Error("no QR code")
	}
	for k, want := range map[string]string{"Cache-Control": "no-store", "Referrer-Policy": "no-referrer"} {
		if w.Header().Get(k) != want {
			t.Errorf("%s = %q", k, w.Header().Get(k))
		}
	}
	csp := w.Header().Get("Content-Security-Policy")
	if !strings.Contains(csp, "default-src 'none'") || strings.Contains(csp, "unsafe-inline") {
		t.Errorf("csp %q", csp)
	}
	if strings.Contains(body, "https://github.com/NezZeen/CoreShift-Release") == false {
		t.Error("no download link")
	}
}

func TestPageViaSubscriptionLinkQuery(t *testing.T) {
	s, _ := testServer(t, users())
	w := get(s.Handler(), "/cs?u=https://sub.example/prefix/"+activeID)
	if w.Code != 200 || !strings.Contains(w.Body.String(), "coreshift://crypt/") {
		t.Fatalf("status %d", w.Code)
	}
}

func TestPageNeutralForInactiveAndUnknown(t *testing.T) {
	s, _ := testServer(t, users())
	a := get(s.Handler(), "/cs/"+disabled)
	b := get(s.Handler(), "/cs/NoSuchUser")
	c := get(s.Handler(), "/cs/a%2F..%2Fb")
	d := get(s.Handler(), "/cs")
	for _, w := range []*httptest.ResponseRecorder{a, b, c, d} {
		if w.Code != 404 {
			t.Fatalf("status %d", w.Code)
		}
		if strings.Contains(w.Body.String(), "sub.example") || strings.Contains(w.Body.String(), "coreshift://") {
			t.Fatal("details in the neutral page")
		}
	}
	// The same page for an inactive and an unknown user (the nonce has the same length).
	if len(a.Body.String()) != len(b.Body.String()) || len(a.Body.String()) != len(d.Body.String()) {
		t.Fatal("answers differ in length")
	}
	if a.Header().Get("Cache-Control") != "no-store" || a.Header().Get("Referrer-Policy") != "no-referrer" {
		t.Error("headers of the neutral page")
	}
	// Russian by Accept-Language.
	ru := get(s.Handler(), "/cs/NoSuchUser", "Accept-Language", "ru-RU,ru;q=0.9,en;q=0.8")
	if !strings.Contains(ru.Body.String(), "Ссылка недоступна") {
		t.Error("no Russian text")
	}
}

type downPanel struct{}

func (downPanel) UserByShortUUID(context.Context, string) (User, error) {
	return User{}, ErrUnavailable
}

func TestPagePanelDown(t *testing.T) {
	s, _ := testServer(t, downPanel{})
	if w := get(s.Handler(), "/cs/"+activeID); w.Code != 503 || strings.Contains(w.Body.String(), "coreshift://") {
		t.Fatalf("status %d", w.Code)
	}
}

func post(h http.Handler, body string, hdr ...string) *httptest.ResponseRecorder {
	r := httptest.NewRequest("POST", "/api/encrypt", strings.NewReader(body))
	for i := 0; i+1 < len(hdr); i += 2 {
		r.Header.Set(hdr[i], hdr[i+1])
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

func TestAPI(t *testing.T) {
	s, _ := testServer(t, users())
	h := s.Handler()
	auth := []string{"Authorization", "Bearer " + botToken}

	if w := post(h, `{"url":"`+subURL+`"}`); w.Code != 401 {
		t.Errorf("no token: %d", w.Code)
	}
	if w := post(h, `{"url":"`+subURL+`"}`, "Authorization", "Bearer wrong"); w.Code != 401 {
		t.Errorf("wrong token: %d", w.Code)
	}
	if w := post(h, `{"url":"https://evil.example/x"}`, auth...); w.Code != 400 {
		t.Errorf("bad prefix: %d", w.Code)
	}
	if w := post(h, `{"url":"https://sub.example.evil.example/x"}`, auth...); w.Code != 400 {
		t.Errorf("look-alike host: %d", w.Code)
	}
	if w := post(h, `{"url":"`+subURL+`","shortUuid":"x"}`, auth...); w.Code != 400 {
		t.Errorf("both: %d", w.Code)
	}
	if w := post(h, `nonsense`, auth...); w.Code != 400 {
		t.Errorf("not json: %d", w.Code)
	}
	for _, body := range []string{`{"url":"` + subURL + `"}`, `{"shortUuid":"` + activeID + `"}`} {
		w := post(h, body, auth...)
		if w.Code != 200 {
			t.Fatalf("%s: %d %s", body, w.Code, w.Body)
		}
		out2 := map[string]string{}
		json.Unmarshal(w.Body.Bytes(), &out2)
		got, err := linkkey.DecryptLink(out2["link"])
		if err != nil || got != subURL {
			t.Fatalf("decrypted %q, %v", got, err)
		}
	}
	if w := post(h, `{"shortUuid":"`+disabled+`"}`, auth...); w.Code != 404 {
		t.Errorf("inactive: %d", w.Code)
	}
}

func TestAPIOffWithoutToken(t *testing.T) {
	s, _ := testServer(t, users())
	s.cfg.BotToken = ""
	if w := post(s.Handler(), `{}`, "Authorization", "Bearer "); w.Code != 404 {
		t.Errorf("%d", w.Code)
	}
}

func TestLogsHaveNoSecrets(t *testing.T) {
	s, logs := testServer(t, users())
	h := s.Handler()
	get(h, "/cs/"+activeID, "X-Real-IP", "203.0.113.7")
	get(h, "/cs/"+disabled)
	get(h, "/cs?u=https://sub.example/"+activeID)
	post(h, `{"url":"`+subURL+`"}`, "Authorization", "Bearer "+botToken)
	post(h, `{"shortUuid":"`+activeID+`"}`, "Authorization", "Bearer wrong-"+botToken)
	out := logs.String()
	if out == "" {
		t.Fatal("no log at all")
	}
	for _, bad := range []string{"SECRET123", "sub.example", activeID, disabled, botToken, "coreshift://", "203.0.113.7", "age1"} {
		if strings.Contains(out, bad) {
			t.Errorf("the log has %q:\n%s", bad, out)
		}
	}
}

func TestRateLimit(t *testing.T) {
	s, _ := testServer(t, users())
	s.cfg.TrustProxy = true
	now := time.Unix(1000, 0)
	var mu sync.Mutex
	s.now = func() time.Time { mu.Lock(); defer mu.Unlock(); return now }
	s.lim = newLimiter(60, 3, s.now)
	h := s.Handler()
	codes := []int{}
	for i := 0; i < 5; i++ {
		codes = append(codes, get(h, "/cs/"+activeID, "X-Real-IP", "198.51.100.1").Code)
	}
	if codes[0] != 200 || codes[2] != 200 || codes[3] != 429 || codes[4] != 429 {
		t.Fatalf("codes %v", codes)
	}
	if get(h, "/cs/"+activeID, "X-Real-IP", "198.51.100.2").Code != 200 {
		t.Error("another address is limited too")
	}
	mu.Lock()
	now = now.Add(2 * time.Second)
	mu.Unlock()
	if get(h, "/cs/"+activeID, "X-Real-IP", "198.51.100.1").Code != 200 {
		t.Error("the limit does not recover")
	}
	if get(h, "/healthz").Code != 200 {
		t.Error("healthz")
	}
}

func TestPanelClient(t *testing.T) {
	var gotPath, gotAuth string
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath, gotAuth = r.URL.Path, r.Header.Get("Authorization")
		switch r.URL.Path {
		case "/api/users/by-short-uuid/" + activeID:
			io.WriteString(w, `{"response":{"shortUuid":"`+activeID+`","status":"ACTIVE","subscriptionUrl":"`+subURL+`"}}`)
		case "/api/users/by-short-uuid/" + disabled:
			io.WriteString(w, `{"response":{"shortUuid":"`+disabled+`","status":"DISABLED","subscriptionUrl":"`+subURL+`"}}`)
		case "/api/users/by-short-uuid/Broken12":
			http.Error(w, "boom", 500)
		default:
			http.Error(w, `{"message":"User not found"}`, 404)
		}
	}))
	defer ts.Close()
	p := NewPanel(ts.URL, "panel-token", time.Second)
	u, err := p.UserByShortUUID(context.Background(), activeID)
	if err != nil || !u.Active || u.SubscriptionURL != subURL {
		t.Fatalf("%+v %v", u, err)
	}
	if gotAuth != "Bearer panel-token" || gotPath != "/api/users/by-short-uuid/"+activeID {
		t.Errorf("request %q %q", gotPath, gotAuth)
	}
	if u, err := p.UserByShortUUID(context.Background(), disabled); err != nil || u.Active {
		t.Errorf("disabled: %+v %v", u, err)
	}
	if _, err := p.UserByShortUUID(context.Background(), "Nobody12"); err != ErrNotFound {
		t.Errorf("unknown: %v", err)
	}
	if _, err := p.UserByShortUUID(context.Background(), "Broken12"); err != ErrUnavailable {
		t.Errorf("500: %v", err)
	}
	if _, err := p.UserByShortUUID(context.Background(), "../etc"); err != ErrNotFound {
		t.Errorf("bad id: %v", err)
	}
	ts.Close()
	_, err = p.UserByShortUUID(context.Background(), activeID)
	if err != ErrUnavailable || strings.Contains(err.Error(), activeID) {
		t.Errorf("down: %v", err)
	}
}

func TestEmbeddedRecipientsMatchPackaging(t *testing.T) {
	want, err := os.ReadFile("../../../packaging/link-recipients.txt")
	if err != nil {
		t.Skip("packaging/link-recipients.txt is not next to the sources")
	}
	if strings.ReplaceAll(string(want), "\r\n", "\n") != strings.ReplaceAll(embeddedRecipients, "\r\n", "\n") {
		t.Fatal("internal/cryptsvc/recipients.txt differs from packaging/link-recipients.txt: copy it again")
	}
	if _, err := defaultRecipient(); err != nil {
		t.Fatal(err)
	}
}

func TestLoadConfig(t *testing.T) {
	env := map[string]string{}
	get := func(k string) string { return env[k] }
	if _, err := LoadConfig(get); err == nil || !strings.Contains(err.Error(), "CRYPT_PANEL_URL") || !strings.Contains(err.Error(), "CRYPT_PANEL_TOKEN") {
		t.Fatalf("empty: %v", err)
	}
	env["CRYPT_PANEL_URL"] = "http://remnawave:3000/"
	env["CRYPT_PANEL_TOKEN"] = "t"
	env["CRYPT_BOT_TOKEN"] = botToken
	if _, err := LoadConfig(get); err == nil || !strings.Contains(err.Error(), "CRYPT_SUB_PREFIXES") {
		t.Fatalf("no prefixes: %v", err)
	}
	env["CRYPT_SUB_PREFIXES"] = "https://sub.example, https://sub2.example/x"
	c, err := LoadConfig(get)
	if err != nil {
		t.Fatal(err)
	}
	if c.PanelURL != "http://remnawave:3000" || c.SubPrefixes[0] != "https://sub.example/" || !strings.HasPrefix(c.Recipient, "age1") || c.Listen != ":8080" {
		t.Errorf("%+v", c)
	}
	env["CRYPT_RECIPIENT"] = "nonsense"
	if _, err := LoadConfig(get); err == nil {
		t.Error("a bad recipient is accepted")
	}
}
