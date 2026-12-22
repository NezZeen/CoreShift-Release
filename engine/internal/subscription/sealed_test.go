package subscription

import (
	"context"
	"encoding/base64"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"filippo.io/age"

	"coreshift/engine/internal/linkkey"
)

const sealedList = "trojan://pw@203.0.113.5:443?sni=a.example.com#Amsterdam\ntrojan://pw@203.0.113.6:443?sni=b.example.com#Berlin\n"

func sealedPanel(t *testing.T, header http.Header, body []byte) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		for k, v := range header {
			w.Header()[k] = v
		}
		w.Write(body)
	}))
	t.Cleanup(srv.Close)
	return srv
}

func TestFetchDecryptsArmoredBody(t *testing.T) {
	x, _ := age.GenerateX25519Identity()
	pq, _ := age.GenerateHybridIdentity()
	linkkey.SetForTest(t, x.String()+","+pq.String())
	for name, rc := range map[string]string{"age1": x.Recipient().String(), "age1pq1": pq.Recipient().String()} {
		body, err := linkkey.Encrypt([]byte(sealedList), rc, true)
		if err != nil {
			t.Fatal(err)
		}
		srv := sealedPanel(t, http.Header{"Profile-Title": {"Sealed"}}, body)
		f, err := Fetch(context.Background(), srv.Client(), srv.URL+"/sub/TOKEN", "")
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if len(f.Nodes) != 2 || !f.Sealed || f.HideSettings || f.Info.Title != "Sealed" {
			t.Errorf("%s: nodes=%d sealed=%v hide=%v title=%q", name, len(f.Nodes), f.Sealed, f.HideSettings, f.Info.Title)
		}
	}
}

func TestFetchSealedBodyErrors(t *testing.T) {
	other, _ := age.GenerateX25519Identity()
	body, _ := linkkey.Encrypt([]byte(sealedList), other.Recipient().String(), true)
	srv := sealedPanel(t, nil, body)

	// A build without a key.
	_, err := Fetch(context.Background(), srv.Client(), srv.URL+"/sub/TOKEN", "")
	if !errors.Is(err, linkkey.ErrNoKey) {
		t.Errorf("no key: %v", err)
	}
	// A key that is not the one the panel used.
	mine, _ := age.GenerateX25519Identity()
	linkkey.SetForTest(t, mine.String())
	f, err := Fetch(context.Background(), srv.Client(), srv.URL+"/sub/TOKEN", "")
	if !errors.Is(err, linkkey.ErrWrongKey) || len(f.Nodes) != 0 {
		t.Errorf("wrong key: %v", err)
	}
	if err != nil && (strings.Contains(err.Error(), "TOKEN") || strings.Contains(err.Error(), srv.URL)) {
		t.Errorf("error shows the URL: %v", err)
	}
	// Damaged armor.
	srv2 := sealedPanel(t, nil, []byte(linkkey.ArmorHeader+"\n!!!!\n-----END AGE ENCRYPTED FILE-----\n"))
	if _, err := Fetch(context.Background(), srv2.Client(), srv2.URL+"/sub/TOKEN", ""); err == nil {
		t.Error("damaged armor accepted")
	}
}

func TestHideSettings(t *testing.T) {
	for _, tc := range []struct {
		name   string
		header http.Header
		body   string
		want   bool
	}{
		{"header 1", http.Header{"Hide-Settings": {"1"}}, sealedList, true},
		{"header true", http.Header{"Hide-Settings": {" True "}}, sealedList, true},
		{"header 0", http.Header{"Hide-Settings": {"0"}}, sealedList, false},
		{"none", nil, sealedList, false},
		{"body line", nil, "#profile-title: X\n#hide-settings: 1\n" + sealedList, true},
		{"body line spaced", nil, "# hide-settings:true\r\n" + sealedList, true},
		{"body line 0", nil, "#hide-settings: 0\n" + sealedList, false},
		{"in base64 list", nil, base64.StdEncoding.EncodeToString([]byte("#hide-settings: 1\n" + sealedList)), true},
		{"not at line start", nil, "x #hide-settings: 1\n" + sealedList, false},
	} {
		srv := sealedPanel(t, tc.header, []byte(tc.body))
		f, err := Fetch(context.Background(), srv.Client(), srv.URL+"/sub/TOKEN", "")
		if err != nil {
			t.Errorf("%s: %v", tc.name, err)
			continue
		}
		if f.HideSettings != tc.want || f.Sealed || len(f.Nodes) != 2 {
			t.Errorf("%s: hide=%v sealed=%v nodes=%d", tc.name, f.HideSettings, f.Sealed, len(f.Nodes))
		}
	}
}

func TestHideSettingsInsideEncryptedBody(t *testing.T) {
	x, _ := age.GenerateX25519Identity()
	linkkey.SetForTest(t, x.String())
	body, _ := linkkey.Encrypt([]byte("#hide-settings: 1\n"+sealedList), x.Recipient().String(), true)
	srv := sealedPanel(t, nil, body)
	f, err := Fetch(context.Background(), srv.Client(), srv.URL+"/sub/TOKEN", "")
	if err != nil || !f.HideSettings || !f.Sealed {
		t.Errorf("%v hide=%v sealed=%v", err, f.HideSettings, f.Sealed)
	}
}
