package cryptsvc

import (
	"bytes"
	"html/template"
	"net/http"
	"strings"

	"github.com/skip2/go-qrcode"
)

const (
	releasesGitHub = "https://github.com/NezZeen/CoreShift-Release/releases/latest"
	releasesGitLab = "https://gitlab.com/NezZeen/coreshift/-/releases"
)

type texts struct {
	Lang, Title, Lead, Add, Copy, Copied, Scan, NoApp, GitHub, GitLab, Note string
	NeutralTitle, NeutralText                                               string
}

var dict = map[string]texts{
	"en": {
		Lang: "en", Title: "Add to CoreShift", Lead: "CoreShift should open on its own. If it does not, press the button.",
		Add: "Add to CoreShift", Copy: "Copy link", Copied: "Copied", Scan: "Or scan the code with the phone that has CoreShift",
		NoApp: "Do not have CoreShift yet?", GitHub: "Download (GitHub)", GitLab: "Download (GitLab mirror)",
		Note:         "The link works only in CoreShift. Do not pass it on.",
		NeutralTitle: "Link unavailable", NeutralText: "This page cannot be shown. Ask whoever gave you the link.",
	},
	"ru": {
		Lang: "ru", Title: "Добавить в CoreShift", Lead: "CoreShift должен открыться сам. Если этого не случилось, нажмите кнопку.",
		Add: "Добавить в CoreShift", Copy: "Скопировать ссылку", Copied: "Скопировано", Scan: "Или отсканируйте код телефоном, где установлен CoreShift",
		NoApp: "Ещё нет CoreShift?", GitHub: "Скачать (GitHub)", GitLab: "Скачать (зеркало GitLab)",
		Note:         "Ссылка работает только в CoreShift. Не передавайте её другим.",
		NeutralTitle: "Ссылка недоступна", NeutralText: "Эту страницу нельзя показать. Обратитесь к тому, кто дал вам ссылку.",
	},
}

// pickLang takes the first of ru and en in Accept-Language; en otherwise.
func pickLang(h string) string {
	for _, part := range strings.Split(h, ",") {
		tag := strings.ToLower(strings.TrimSpace(strings.SplitN(part, ";", 2)[0]))
		switch {
		case tag == "ru" || strings.HasPrefix(tag, "ru-"):
			return "ru"
		case tag == "en" || strings.HasPrefix(tag, "en-"):
			return "en"
		}
	}
	return "en"
}

const css = `:root{color-scheme:light dark;--bg:#f5f6f8;--fg:#14171c;--card:#fff;--mut:#5d6674;--acc:#2f6df6;--accfg:#fff;--line:#dde1e8}
@media (prefers-color-scheme:dark){:root{--bg:#0f1115;--fg:#e8eaee;--card:#181b21;--mut:#9aa3b2;--acc:#5b8cff;--accfg:#0b0d11;--line:#2a2f38}}
*{box-sizing:border-box}body{margin:0;min-height:100vh;display:flex;align-items:center;justify-content:center;padding:16px;background:var(--bg);color:var(--fg);font:16px/1.5 system-ui,-apple-system,"Segoe UI",Roboto,sans-serif}
main{width:100%;max-width:440px;background:var(--card);border:1px solid var(--line);border-radius:16px;padding:24px;text-align:center}
h1{font-size:22px;margin:0 0 8px}p{margin:8px 0;color:var(--mut)}
.btn{display:block;width:100%;margin:16px 0 8px;padding:14px;border:0;border-radius:12px;background:var(--acc);color:var(--accfg);font:inherit;font-weight:600;text-decoration:none;cursor:pointer}
.btn.alt{background:transparent;color:var(--acc);border:1px solid var(--line);margin:8px 0}
.qr{display:inline-block;background:#fff;padding:8px;border-radius:12px;margin:12px 0 4px}.qr svg{display:block;width:200px;height:200px}
.dl a{color:var(--acc);margin:0 6px;white-space:nowrap}small{color:var(--mut)}hr{border:0;border-top:1px solid var(--line);margin:20px 0}`

var pageTmpl = template.Must(template.New("page").Parse(`<!doctype html>
<html lang="{{.T.Lang}}"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1">
<meta name="referrer" content="no-referrer"><meta name="robots" content="noindex,nofollow">
<title>{{.T.Title}}</title><style nonce="{{.Nonce}}">{{.CSS}}</style></head>
<body><main>
<h1>{{.T.Title}}</h1><p>{{.T.Lead}}</p>
<a id="add" class="btn" href="{{.Link}}">{{.T.Add}}</a>
<button id="copy" class="btn alt" type="button" data-done="{{.T.Copied}}" data-link="{{.LinkText}}">{{.T.Copy}}</button>
{{if .QR}}<hr><p>{{.T.Scan}}</p>
<div class="qr" role="img" aria-label="QR">{{.QR}}</div>
{{end}}<hr><p>{{.T.NoApp}}</p>
<p class="dl"><a href="{{.GitHub}}" rel="noreferrer noopener">{{.T.GitHub}}</a><a href="{{.GitLab}}" rel="noreferrer noopener">{{.T.GitLab}}</a></p>
<p><small>{{.T.Note}}</small></p>
</main>
<script nonce="{{.Nonce}}">
(function(){var a=document.getElementById("add"),c=document.getElementById("copy");
setTimeout(function(){location.href=a.getAttribute("href")},400);
c.addEventListener("click",function(){var t=c.getAttribute("data-link"),d=c.getAttribute("data-done");
var ok=function(){c.textContent=d};
if(navigator.clipboard&&navigator.clipboard.writeText){navigator.clipboard.writeText(t).then(ok,function(){})}})})();
</script></body></html>`))

var neutralTmpl = template.Must(template.New("neutral").Parse(`<!doctype html>
<html lang="{{.T.Lang}}"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1">
<meta name="robots" content="noindex,nofollow"><title>{{.T.NeutralTitle}}</title><style nonce="{{.Nonce}}">{{.CSS}}</style></head>
<body><main><h1>{{.T.NeutralTitle}}</h1><p>{{.T.NeutralText}}</p></main></body></html>`))

func cspFor(nonce string) string {
	return "default-src 'none'; style-src 'nonce-" + nonce + "'; script-src 'nonce-" + nonce +
		"'; base-uri 'none'; form-action 'none'; frame-ancestors 'none'"
}

func renderNeutral(w http.ResponseWriter, lang string, status int) {
	nonce := newNonce()
	var buf bytes.Buffer
	if err := neutralTmpl.Execute(&buf, map[string]any{"T": dict[lang], "Nonce": nonce, "CSS": template.CSS(css)}); err != nil {
		http.Error(w, "error", http.StatusInternalServerError)
		return
	}
	securityHeaders(w, cspFor(nonce))
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)
	w.Write(buf.Bytes())
}

func renderPage(w http.ResponseWriter, lang, link string) {
	nonce := newNonce()
	qr, err := qrSVG(link)
	if err != nil {
		qr = ""
	}
	var buf bytes.Buffer
	err = pageTmpl.Execute(&buf, map[string]any{
		"T": dict[lang], "Nonce": nonce, "CSS": template.CSS(css),
		"Link": template.URL(link), "LinkText": link, "QR": template.HTML(qr),
		"GitHub": releasesGitHub, "GitLab": releasesGitLab,
	})
	if err != nil {
		http.Error(w, "error", http.StatusInternalServerError)
		return
	}
	securityHeaders(w, cspFor(nonce))
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Write(buf.Bytes())
}

// qrSVG draws the QR code as inline SVG: no image, no external resource.
func qrSVG(text string) (string, error) {
	q, err := qrcode.New(text, qrcode.Low)
	if err != nil {
		return "", err
	}
	q.DisableBorder = true
	bm := q.Bitmap()
	n := len(bm)
	var b strings.Builder
	b.WriteString(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 `)
	b.WriteString(itoa(n) + " " + itoa(n))
	b.WriteString(`" shape-rendering="crispEdges"><path fill="#000" d="`)
	for y, row := range bm {
		for x := 0; x < len(row); {
			if !row[x] {
				x++
				continue
			}
			start := x
			for x < len(row) && row[x] {
				x++
			}
			b.WriteString("M" + itoa(start) + " " + itoa(y) + "h" + itoa(x-start) + "v1h-" + itoa(x-start) + "z")
		}
	}
	b.WriteString(`"/></svg>`)
	return b.String(), nil
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var d [20]byte
	i := len(d)
	for n > 0 {
		i--
		d[i] = byte('0' + n%10)
		n /= 10
	}
	return string(d[i:])
}
