package livewire

import (
	"bytes"
	"embed"
	"encoding/json"
	"fmt"
	"html"
	"net/http"
	"regexp"
	"strings"

	"go.laravel.com/config"
	"go.laravel.com/routing"
	"go.laravel.com/web"
)

// dist is livewire.js, as Livewire's PHP package ships it in dist/: the
// official client, unchanged, under its MIT license in dist/LICENSE.md.
//
//go:embed dist
var dist embed.FS

// assetVersion returns the build hash from dist/manifest.json, which
// versions the script URL.
func assetVersion() string {
	raw, err := dist.ReadFile("dist/manifest.json")
	if err != nil {
		return "dev"
	}
	var manifest map[string]string
	if err := json.Unmarshal(raw, &manifest); err != nil || manifest["/livewire.js"] == "" {
		return "dev"
	}

	return manifest["/livewire.js"]
}

// scriptFile names the build to serve: minified unless APP_DEBUG is on, and
// CSP-safe when LIVEWIRE_CSP_SAFE is on.
func (lw *Livewire) scriptFile() string {
	name := "livewire"
	if lw.config.CSPSafe {
		name += ".csp"
	}
	if !lw.debug {
		name += ".min"
	}

	return name + ".js"
}

// ScriptURL returns the URL of livewire.js, with its build hash for cache
// busting.
func (lw *Livewire) ScriptURL() string {
	url := lw.config.AssetURL
	if url == "" {
		url = lw.config.Prefix + "/" + lw.publicScriptName()
	}
	url = strings.TrimRight(url, "/")
	separator := "?"
	if strings.Contains(url, "?") {
		separator = "&"
	}
	version := lw.assetHash
	if lw.config.CSPSafe {
		version += "-csp"
	}

	return url + separator + "id=" + version
}

// publicScriptName is the path the script is served at: livewire.js in
// debug mode and livewire.min.js otherwise, whichever build backs it.
func (lw *Livewire) publicScriptName() string {
	if lw.debug {
		return "livewire.js"
	}

	return "livewire.min.js"
}

// UpdateURI returns the path of the update endpoint.
func (lw *Livewire) UpdateURI() string {
	return lw.config.Prefix + "/update"
}

// Styles returns Livewire's styles, as @livewireStyles.
func (lw *Livewire) Styles() string {
	css := `<!-- Livewire Styles --><style>` +
		`[wire\:loading][wire\:loading], [wire\:loading\.delay][wire\:loading\.delay], [wire\:loading\.list-item][wire\:loading\.list-item], [wire\:loading\.inline-block][wire\:loading\.inline-block], [wire\:loading\.inline][wire\:loading\.inline], [wire\:loading\.block][wire\:loading\.block], [wire\:loading\.flex][wire\:loading\.flex], [wire\:loading\.table][wire\:loading\.table], [wire\:loading\.grid][wire\:loading\.grid], [wire\:loading\.inline-flex][wire\:loading\.inline-flex] {display: none;}` +
		`[wire\:loading\.delay\.none][wire\:loading\.delay\.none], [wire\:loading\.delay\.shortest][wire\:loading\.delay\.shortest], [wire\:loading\.delay\.shorter][wire\:loading\.delay\.shorter], [wire\:loading\.delay\.short][wire\:loading\.delay\.short], [wire\:loading\.delay\.default][wire\:loading\.delay\.default], [wire\:loading\.delay\.long][wire\:loading\.delay\.long], [wire\:loading\.delay\.longer][wire\:loading\.delay\.longer], [wire\:loading\.delay\.longest][wire\:loading\.delay\.longest] {display: none;}` +
		`[wire\:offline][wire\:offline] {display: none;}` +
		`[wire\:dirty]:not(textarea):not(input):not(select) {display: none;}` +
		`:root {--livewire-progress-bar-color: ` + html.EscapeString(lw.config.ProgressBarColor) + `;}` +
		`[x-cloak="x-cloak"], [x-cloak=""] {display: none !important;}` +
		`[wire\:cloak="wire:cloak"], [wire\:cloak=""] {display: none !important;}` +
		`dialog#livewire-error::backdrop {background-color: rgba(0, 0, 0, .6);}` +
		`</style>`

	return css
}

// Scripts returns the script tag that loads livewire.js, as
// @livewireScripts. csrf is the session's CSRF token, which the client sends
// with every update.
func (lw *Livewire) Scripts(csrf string) string {
	progress := ""
	if !lw.config.ShowProgressBar {
		progress = " data-no-progress-bar"
	}
	label := ""
	if lw.debug {
		label = "<!-- Livewire Scripts -->\n"
	}

	return fmt.Sprintf(`%s<script src="%s"%s data-csrf="%s" data-module-url="%s" data-update-uri="%s"></script>`,
		label, html.EscapeString(lw.ScriptURL()), progress, html.EscapeString(csrf),
		html.EscapeString(lw.config.Prefix), html.EscapeString(lw.UpdateURI()))
}

// ScriptConfig returns the configuration script for applications that
// bundle livewire.js themselves, as @livewireScriptConfig.
func (lw *Livewire) ScriptConfig(csrf string) string {
	progress := ""
	if !lw.config.ShowProgressBar {
		progress = "data-no-progress-bar"
	}
	cfg, _ := json.Marshal(map[string]string{
		"csrf":        csrf,
		"uri":         lw.UpdateURI(),
		"moduleUrl":   lw.config.Prefix,
		"progressBar": progress,
		"nonce":       "",
	})

	return `<script data-navigate-once="true">window.livewireScriptConfig = ` + string(cfg) + `;</script>`
}

// assetRoutes serves livewire.js and its source maps, outside the web group
// since they need no session.
func (lw *Livewire) assetRoutes(route *routing.Router, _ *config.Config) {
	route.Get(lw.config.Prefix+"/livewire.js", lw.serveScript).Name("livewire.script")
	route.Get(lw.config.Prefix+"/livewire.min.js", lw.serveScript).Name("livewire.script.min")
	route.Get(lw.config.Prefix+"/livewire.min.js.map", lw.serveDist("livewire.min.js.map", "application/json")).Name("livewire.map")
	route.Get(lw.config.Prefix+"/livewire.csp.min.js.map", lw.serveDist("livewire.csp.min.js.map", "application/json")).Name("livewire.map.csp")
}

func (lw *Livewire) serveScript(r *web.Request) *web.Response {
	return lw.serveDist(lw.scriptFile(), "application/javascript; charset=utf-8")(r)
}

func (lw *Livewire) serveDist(name, contentType string) web.Handler {
	return func(r *web.Request) *web.Response {
		body, err := dist.ReadFile("dist/" + name)
		if err != nil {
			return web.Abort(http.StatusNotFound)
		}
		etag := `"` + lw.assetHash + "-" + name + `"`
		if r.Header.Get("If-None-Match") == etag {
			return web.NoContent().WithStatus(http.StatusNotModified)
		}
		res := web.Text(string(body)).
			WithHeader("Content-Type", contentType).
			WithHeader("ETag", etag)
		if r.URL.Query().Has("id") {
			res = res.WithHeader("Cache-Control", "public, max-age=31536000")
		} else {
			res = res.WithHeader("Cache-Control", "public, max-age=3600")
		}

		return res
	}
}

// InjectAssets is the web middleware that adds Livewire's styles and script
// to HTML pages that render a component, as inject_assets does. The package
// adds it to the web group unless LIVEWIRE_INJECT_ASSETS is off.
type InjectAssets struct{}

var (
	headClose = regexp.MustCompile(`(?i)</head\s*>`)
	bodyClose = regexp.MustCompile(`(?i)</body\s*>`)
)

// Handle injects the assets into the response.
func (InjectAssets) Handle(r *web.Request, next web.Next) *web.Response {
	res := next(r)
	if res == nil || len(res.Body) == 0 || r.Header.Get("X-Livewire") != "" {
		return res
	}
	if ct := res.Header.Get("Content-Type"); ct != "" && !strings.Contains(ct, "text/html") {
		return res
	}
	body := res.Body
	if !bytes.Contains(body, []byte("wire:snapshot")) || !bytes.Contains(bytes.ToLower(body), []byte("</html>")) {
		return res
	}
	if bytes.Contains(body, []byte("data-update-uri")) || bytes.Contains(body, []byte("livewireScriptConfig")) {
		return res
	}
	lw := From(r)
	token := ""
	if r.HasSession() {
		token = r.Session().Token()
	}
	res.Body = injectAssets(body, lw.Styles(), lw.Scripts(token))

	return res
}

// injectAssets puts styles before </head> and the script before </body>.
func injectAssets(body []byte, styles, scripts string) []byte {
	if loc := headClose.FindIndex(body); loc != nil {
		body = append(body[:loc[0]:loc[0]], append([]byte(styles), body[loc[0]:]...)...)
	} else {
		body = append([]byte(styles), body...)
	}
	if loc := bodyClose.FindIndex(body); loc != nil {
		body = append(body[:loc[0]:loc[0]], append([]byte(scripts), body[loc[0]:]...)...)
	} else {
		body = append(body, []byte(scripts)...)
	}

	return body
}
