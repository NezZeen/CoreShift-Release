package ruleset

import (
	"os"
	"testing"
)

// The lists come from the network: a v2ray geosite.dat or geoip.dat from a
// link the user gave, a GitHub listing of rule sets, a sing-box rule set.
// No input may make their reading panic: it runs on the service. Run with:
// go test ./internal/ruleset -fuzz FuzzDat (FuzzRuleSet, FuzzIndex)
func FuzzDat(f *testing.F) {
	site := message(
		bytesField(1, geoSite("google", datDomain{value: "google.com"}, datDomain{kind: 2, value: "youtube.com", attrs: []string{"ads"}}, datDomain{kind: 1, value: `^(.*\.)?g\.co$`})),
		bytesField(1, geoSite("ru", datDomain{kind: 3, value: "yandex.ru"})),
	)
	ip := message(bytesField(1, geoIP("ru", false, "5.255.255.0/24", "2a02:6b8::/32")), bytesField(1, geoIP("private", true, "10.0.0.0/8")))
	f.Add(site, false, "google@ads")
	f.Add(site, false, "RU")
	f.Add(ip, true, "ru")
	f.Add(ip, true, "private")
	f.Fuzz(func(t *testing.T, dat []byte, isIP bool, name string) {
		Categories(dat)
		CheckDat(dat)
		if b, err := FromDat(dat, isIP, name); err == nil {
			// What it makes is a rule set the service writes for a core.
			Validate(b, isIP)
			Describe(b)
		}
	})
}

func FuzzRuleSet(f *testing.F) {
	for _, name := range []string{"geosite-category-media-ru-blocked.srs", "geosite-google.srs"} {
		b, err := os.ReadFile("data/" + name)
		if err != nil {
			f.Fatal(err)
		}
		f.Add(b, false)
	}
	f.Fuzz(func(t *testing.T, b []byte, ip bool) {
		Validate(b, ip)
		Describe(b)
	})
}

func FuzzIndex(f *testing.F) {
	f.Add([]byte(`{"tree":[{"path":"geosite-google.srs"},{"path":"geosite-google@cn.srs"},{"path":"geoip-ru.srs"},{"path":"README.md"}],"truncated":false}`), "geosite")
	f.Add([]byte(`{"tree":[]}`), "geoip")
	f.Fuzz(func(t *testing.T, b []byte, kind string) {
		names, err := ParseIndex(b, kind)
		if err != nil {
			return
		}
		Resolve(names, kind)
		Suggest(names, kind, 5)
		Complete(names, kind, 5)
	})
}
