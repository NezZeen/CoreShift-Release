package node

import (
	"encoding/json"
	"strings"
	"testing"
)

// FuzzSanitizeXHTTPExtra: whatever a panel puts into extra, what is left
// holds only the options SanitizeXHTTPExtra lets through: cleaned again it
// stays the same, and no file, key log or socket option is in it under any
// spelling. Run with: go test ./internal/node -fuzz FuzzSanitizeXHTTPExtra
func FuzzSanitizeXHTTPExtra(f *testing.F) {
	for _, s := range []string{
		`{"xPaddingBytes":"100-1000","headers":{"a":"b"},"xmux":{"maxConcurrency":"16-32","hKeepAlivePeriod":30}}`,
		`{"downloadSettings":{"address":"d.example.com","port":443,"network":"xhttp","security":"tls",` +
			`"tlsSettings":{"serverName":"d","masterKeyLog":"C:\\evil.log","certificates":[{"certificateFile":"a.pem"}]},` +
			`"sockopt":{"dialerProxy":"direct"},"xhttpSettings":{"path":"/x","extra":{"sockopt":{}}}}}`,
		`{"downloadSettings":{"realitySettings":{"publicKey":"k","shortId":"ab","show":true}}}`,
		`{"xmux":{"maxConnections":{"from":1,"to":{"x":1}}},"Sockopt":{},"SOCKOPT":{}}`,
		`{"headers":{"a":1,"b":"c"},"scMaxEachPostBytes":[1,2]}`,
		`{"xmux":{},"xmux":{"sockopt":1}}`,
		`[]`, `null`, `"x"`, `{}`, `{"a":1} {"b":2}`,
	} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, raw string) {
		out, err := SanitizeXHTTPExtra(raw)
		if err != nil || out == "" {
			return
		}
		again, err := SanitizeXHTTPExtra(out)
		if err != nil || again != out {
			t.Fatalf("cleaned twice it changes:\n%s\n%s (%v)", out, again, err)
		}
		var v any
		if err := json.Unmarshal([]byte(out), &v); err != nil {
			t.Fatalf("not JSON: %s", out)
		}
		if _, ok := v.(map[string]any); !ok {
			t.Fatalf("not an object: %s", out)
		}
		var walk func(any)
		walk = func(v any) {
			switch x := v.(type) {
			case map[string]any:
				for k, y := range x {
					l := strings.ToLower(k)
					for _, bad := range []string{"sockopt", "dialerproxy", "certificate", "keyfile", "keylog", "masterkeylog", "allowinsecure", "interface", "mark", "extra"} {
						if strings.Contains(l, bad) {
							t.Fatalf("%q let through: %s", k, out)
						}
					}
					// Header names are the panel's to choose, and harmless.
					if k != "headers" {
						walk(y)
					}
				}
			case []any:
				for _, y := range x {
					walk(y)
				}
			}
		}
		walk(v)
	})
}
