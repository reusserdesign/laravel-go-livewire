package livewire_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"html"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"go.laravel.com/laraveltest"
	"go.laravel.com/storage"
	"go.laravel.com/webtest"

	"github.com/reusserdesign/laravel-go-livewire/livewiretest"

	livewire "github.com/reusserdesign/laravel-go-livewire"
)

var snapshotAttr = regexp.MustCompile(`wire:snapshot="([^"]*)"`)

// snapshotFrom returns the first snapshot embedded in markup.
func snapshotFrom(t *testing.T, markup string) string {
	t.Helper()
	m := snapshotAttr.FindStringSubmatch(markup)
	if m == nil {
		t.Fatalf("no snapshot in:\n%s", markup)
	}

	return html.UnescapeString(m[1])
}

func postUpdate(client *laraveltest.Client, snapshot string, updates map[string]any, calls []map[string]any) *webtest.Response {
	if updates == nil {
		updates = map[string]any{}
	}
	if calls == nil {
		calls = []map[string]any{}
	}

	return client.WithHeader("X-Livewire", "1").WithHeader("Sec-Fetch-Site", "same-origin").
		PostJSON("/livewire/update", map[string]any{
			"_token":     "",
			"components": []any{map[string]any{"snapshot": snapshot, "updates": updates, "calls": calls}},
		})
}

func TestComponentsRenderInViewsWithAssetsInjected(t *testing.T) {
	client := newApp(t)
	res := client.Get("/home").AssertOK().AssertSee("Count: 3")
	body := res.Body
	for _, want := range []string{`wire:snapshot="`, `wire:effects="`, `wire:id="`, `wire:name="counter"`, `<!-- Livewire Styles -->`, `data-update-uri="/livewire/update"`, `src="/livewire/livewire.js?id=`} {
		if !strings.Contains(body, want) {
			t.Errorf("the page is missing %q:\n%s", want, body)
		}
	}
	if strings.Index(body, "Livewire Styles") > strings.Index(body, "</head>") {
		t.Error("styles were injected outside the head")
	}
	if strings.Index(body, "data-update-uri") > strings.Index(body, "</body>") {
		t.Error("the script was injected after the body")
	}

	plain := client.Get("/plain").AssertOK().Body
	if strings.Contains(plain, "data-update-uri") {
		t.Error("assets were injected into a page without components")
	}
}

func TestAssetInjectionCanBeTurnedOff(t *testing.T) {
	client := newApp(t, laraveltest.Env(map[string]string{"LIVEWIRE_INJECT_ASSETS": "false"}))
	if strings.Contains(client.Get("/home").AssertOK().Body, "data-update-uri") {
		t.Fatal("assets were injected with LIVEWIRE_INJECT_ASSETS off")
	}
}

func TestTheRenderedSnapshotDrivesUpdates(t *testing.T) {
	client := newApp(t)
	snapshot := snapshotFrom(t, client.Get("/mounted").AssertOK().Body)

	res := postUpdate(client, snapshot, map[string]any{"count": 20}, []map[string]any{{"method": "increment", "params": []any{}}}).AssertOK()
	var body struct {
		Components []struct {
			Snapshot string         `json:"snapshot"`
			Effects  map[string]any `json:"effects"`
		} `json:"components"`
		Assets []any `json:"assets"`
	}
	if err := json.Unmarshal([]byte(res.Body), &body); err != nil {
		t.Fatal(err)
	}
	if len(body.Components) != 1 || body.Assets == nil {
		t.Fatalf("unexpected response: %s", res.Body)
	}
	effects := body.Components[0].Effects
	if !strings.Contains(effects["html"].(string), "Count: 21") {
		t.Fatalf("html effect = %v", effects["html"])
	}
	if returns, ok := effects["returns"].([]any); !ok || len(returns) != 1 {
		t.Fatalf("returns effect = %v", effects["returns"])
	}
	var snap struct {
		Data     map[string]any `json:"data"`
		Memo     map[string]any `json:"memo"`
		Checksum string         `json:"checksum"`
	}
	if err := json.Unmarshal([]byte(body.Components[0].Snapshot), &snap); err != nil {
		t.Fatal(err)
	}
	if snap.Data["count"] != float64(21) || snap.Memo["name"] != "counter" || len(snap.Checksum) != 64 {
		t.Fatalf("unexpected snapshot: %s", body.Components[0].Snapshot)
	}

	// The browser re-encodes the snapshot it sends back, and merges children
	// into the memo; the checksum still holds.
	var generic map[string]any
	_ = json.Unmarshal([]byte(body.Components[0].Snapshot), &generic)
	generic["memo"].(map[string]any)["children"] = map[string]any{"lw-1": []any{"div", "abc"}}
	reencoded, _ := json.Marshal(generic)
	postUpdate(client, string(reencoded), nil, nil).AssertOK()
}

func TestTamperedSnapshotsAreRejected(t *testing.T) {
	client := newApp(t)
	snapshot := snapshotFrom(t, client.Get("/mounted").AssertOK().Body)
	tampered := strings.Replace(snapshot, `"count":9`, `"count":1000`, 1)
	if tampered == snapshot {
		t.Fatalf("the snapshot doesn't hold the count: %s", snapshot)
	}
	postUpdate(client, tampered, nil, nil).AssertStatus(419)
	renamed := strings.Replace(snapshot, `"name":"counter"`, `"name":"types"`, 1)
	postUpdate(client, renamed, nil, nil).AssertStatus(419)
	postUpdate(client, "not json", nil, nil).AssertStatus(419)
}

func TestTheUpdateEndpointNeedsLivewireHeaders(t *testing.T) {
	client := newApp(t).WithHeader("Sec-Fetch-Site", "same-origin")
	client.PostJSON("/livewire/update", map[string]any{"components": []any{}}).AssertNotFound()
	client.WithHeader("X-Livewire", "1").PostJSON("/livewire/update", map[string]any{"components": []any{}}).AssertNotFound()
	client.WithHeader("X-Livewire", "1").PostJSON("/livewire/update", map[string]any{"components": []any{map[string]any{"snapshot": ""}}}).AssertNotFound()
}

func TestPayloadLimits(t *testing.T) {
	client := newApp(t, laraveltest.Env(map[string]string{
		"LIVEWIRE_PAYLOAD_MAX_CALLS":         "1",
		"LIVEWIRE_PAYLOAD_MAX_NESTING_DEPTH": "2",
	}))
	snapshot := snapshotFrom(t, client.Get("/mounted").AssertOK().Body)
	call := map[string]any{"method": "increment", "params": []any{}}
	postUpdate(client, snapshot, nil, []map[string]any{call, call}).AssertUnprocessable()
	postUpdate(client, snapshot, map[string]any{"count.a.b": 1}, nil).AssertUnprocessable()
}

func TestPayloadSizeAndComponentLimits(t *testing.T) {
	client := newApp(t, laraveltest.Env(map[string]string{
		"LIVEWIRE_PAYLOAD_MAX_SIZE":       "2048",
		"LIVEWIRE_PAYLOAD_MAX_COMPONENTS": "1",
	}))
	snapshot := snapshotFrom(t, client.Get("/mounted").AssertOK().Body)
	postUpdate(client, snapshot, map[string]any{"count": 1}, nil).AssertOK()
	postUpdate(client, snapshot, map[string]any{"count": strings.Repeat("9", 4096)}, nil).AssertStatus(413)

	component := map[string]any{"snapshot": snapshot, "updates": map[string]any{}, "calls": []any{}}
	client.WithHeader("X-Livewire", "1").WithHeader("Sec-Fetch-Site", "same-origin").
		PostJSON("/livewire/update", map[string]any{"components": []any{component, component}}).
		AssertUnprocessable()
}

func TestTheScriptIsServed(t *testing.T) {
	client := newApp(t)
	res := client.Get("/livewire/livewire.js?id=abc").AssertOK().AssertHeaderContains("Content-Type", "javascript")
	if !strings.Contains(res.Body, "Livewire") || len(res.Body) < 100000 {
		t.Fatal("livewire.js isn't the Livewire client")
	}
	res.AssertHeaderContains("Cache-Control", "max-age=31536000")
	client.Get("/livewire/livewire.min.js").AssertOK()
	client.Get("/livewire/livewire.min.js.map").AssertOK().AssertHeaderContains("Content-Type", "json")
}

func TestThePrefixIsConfigurable(t *testing.T) {
	client := newApp(t, laraveltest.Env(map[string]string{"LIVEWIRE_PREFIX": "wire"}))
	client.Get("/wire/livewire.js").AssertOK()
	if !strings.Contains(client.Get("/home").Body, `data-update-uri="/wire/update"`) {
		t.Fatal("the script tag doesn't use the prefix")
	}
	livewiretest.Test(t, client, "counter").Call("increment").AssertSet("count", 1)
}

func TestNestedComponentsKeepTheirOwnState(t *testing.T) {
	test := livewiretest.Test(t, newApp(t), "parent").
		AssertSee("Parent 0", "Count: 5")
	html := test.HTML(true)
	if strings.Count(html, "wire:snapshot=") != 2 {
		t.Fatalf("expected the parent and one child snapshot:\n%s", html)
	}
	if !strings.Contains(html, `wire:key="lw-`) {
		t.Fatalf("the child has no key:\n%s", html)
	}

	test.Call("bump").AssertSee("Parent 1")
	updated := test.HTML(true)
	if strings.Contains(updated, "wire:snapshot=") {
		t.Fatalf("the child should render as a stub on update:\n%s", updated)
	}
	if !regexp.MustCompile(`<div wire:id="[A-Za-z0-9]+" wire:name="counter" wire:key="lw-[0-9a-f]+-0"></div>`).MatchString(updated) {
		t.Fatalf("missing child stub:\n%s", updated)
	}

	test.Set("show", true).AssertSee("Count: 7")
	if !strings.Contains(test.HTML(), `wire:key="second"`) {
		t.Fatalf("the new child has no explicit key:\n%s", test.HTML())
	}
}

func TestLazyComponentsRenderAPlaceholderThenLoad(t *testing.T) {
	test := livewiretest.Test(t, newApp(t), "slow", livewire.Params{"label": "L"}).
		AssertSee("Loading...").
		AssertDontSee("one").
		AssertCount("items", 0)
	markup := test.HTML()
	m := regexp.MustCompile(`x-intersect="\$wire.__lazyLoad\(&#39;([^&]+)&#39;\)"`).FindStringSubmatch(markup)
	if m == nil {
		t.Fatalf("no lazy loader in:\n%s", markup)
	}
	test.Call("__lazyLoad", m[1]).
		AssertSee("L", "one", "two").
		AssertSet("label", "L").
		AssertCount("items", 2)

	// Loading again does nothing.
	test.Call("__lazyLoad", m[1]).AssertCount("items", 2)
}

// A lazy component without a Placeholder method renders the configured
// placeholder view, or an empty div.
func TestLazyPlaceholderViews(t *testing.T) {
	client := newApp(t, laraveltest.Env(map[string]string{"LIVEWIRE_COMPONENT_PLACEHOLDER": "placeholders.spinner"}))
	livewiretest.Test(t, client, "lifecycle", livewire.Params{"lazy": true, "name": "Taylor"}).
		AssertSeeHTML(`<p x-intersect="$wire.__lazyLoad(`, `class="spinner">Hold on, </p>`).
		AssertCount("log", 0)

	test := livewiretest.Test(t, newApp(t), "lifecycle", livewire.Params{"lazy": true})
	if !regexp.MustCompile(`^<div x-intersect="[^"]+" wire:id="[^"]+" wire:name="lifecycle"></div>$`).MatchString(test.HTML()) {
		t.Fatalf("placeholder = %s", test.HTML())
	}
}

func TestLazyLoadRejectsForgedParams(t *testing.T) {
	test := livewiretest.Test(t, newApp(t), "slow")
	test.Call("__lazyLoad", "eyJjb21wb25lbnQiOiJzbG93In0=").AssertStatus(419)
}

func TestLazyCanBeTurnedOffPerMount(t *testing.T) {
	livewiretest.Test(t, newApp(t), "slow", livewire.Params{"lazy": false}).
		AssertSee("one", "two").
		AssertDontSee("Loading...")
	livewiretest.Test(t, newApp(t), "counter", livewire.Params{"lazy": "on-load"}).
		AssertSeeHTML(`x-init="$wire.__lazyLoad(`)
}

func TestFullPageComponents(t *testing.T) {
	client := newApp(t)
	res := client.Get("/posts/hello").AssertOK().AssertSee("Showing post hello")
	res.AssertTitle("Post hello")
	if !strings.Contains(res.Body, "<main><article") || !strings.Contains(res.Body, "data-update-uri") {
		t.Fatalf("the page didn't render in the layout with assets:\n%s", res.Body)
	}
	client.Get("/posts/secret").AssertRedirect("/login")
	client.Get("/counter").AssertOK().AssertSee("Count: 0")
}

func TestFullPagesFallBackToThePackageLayout(t *testing.T) {
	client := newApp(t, laraveltest.Env(map[string]string{"LIVEWIRE_LAYOUT": "layouts.missing"}))
	res := client.Get("/posts/hi").AssertOK().AssertTitle("Post hi")
	if !strings.Contains(res.Body, `<meta name="csrf-token"`) {
		t.Fatalf("not the package layout:\n%s", res.Body)
	}
}

func TestFileUploads(t *testing.T) {
	client := newApp(t, laraveltest.FakeDisk())
	png := tinyPNG(t)
	test := livewiretest.Test(t, client, "uploader").
		Call("save").
		AssertHasErrors("photo").
		Upload("photo", webtest.File{Name: "avatar.png", Content: png}).
		AssertDispatched("upload:finished").
		AssertSee(fmt.Sprintf("avatar.png %d", len(png)))
	value, _ := test.Get("photo").(string)
	if !strings.HasPrefix(value, "livewire-file:") {
		t.Fatalf("photo = %v", test.Get("photo"))
	}
	test.Call("save").AssertHasNoErrors().AssertSet("stored", "photos/avatar.png")
	stored, err := storage.From(client.Context()).Get(client.Context(), "photos/avatar.png")
	if err != nil || string(stored) != string(png) {
		t.Fatalf("stored file = %q, %v", stored, err)
	}

	filename := strings.SplitN(strings.TrimPrefix(value, "livewire-file:"), ":", 2)[1]
	test.Call("_removeUpload", "photo", filename).
		AssertDispatched("upload:removed").
		AssertSet("photo", nil)
}

func TestMultipleFileUploads(t *testing.T) {
	client := newApp(t, laraveltest.FakeDisk())
	test := livewiretest.Test(t, client, "uploader").
		Upload("photos", webtest.File{Name: "a.png", Content: []byte("a")}, webtest.File{Name: "b.png", Content: []byte("b")}).
		AssertSee("a.png", "b.png")
	value, _ := test.Get("photos").(string)
	if !strings.HasPrefix(value, "livewire-files:") {
		t.Fatalf("photos = %v", test.Get("photos"))
	}
	test.Upload("photos", webtest.File{Name: "c.png", Content: []byte("c")}, webtest.File{Name: "d.png", Content: []byte("d")}).
		AssertSee("a.png", "b.png", "c.png", "d.png")
}

func TestUploadsOverTheLimitFailValidation(t *testing.T) {
	client := newApp(t, laraveltest.FakeDisk(), laraveltest.Env(map[string]string{"LIVEWIRE_TEMPORARY_FILE_UPLOAD_MAX_SIZE": "1"}))
	livewiretest.Test(t, client, "uploader").
		Upload("photo", webtest.File{Name: "big.png", Content: make([]byte, 2048)}).
		AssertHasErrorMessage("photo", "The photo field must not be greater than 1 kilobytes.").
		AssertDispatched("upload:errored")
}

func TestUploadEndpointNeedsASignature(t *testing.T) {
	client := newApp(t, laraveltest.FakeDisk())
	client.WithHeader("Sec-Fetch-Site", "same-origin").
		Upload("/livewire/upload-file", nil, webtest.File{Field: "files[]", Name: "a.png", Content: []byte("a")}).
		AssertUnauthorized()
}

func TestForgedUploadReferencesAreRejected(t *testing.T) {
	client := newApp(t, laraveltest.FakeDisk())
	livewiretest.Test(t, client, "uploader").
		Call("_finishUpload", "photo", []string{"deadbeef:someone-elses.bin"}, false).
		AssertForbidden()
}

func TestPreviewURLs(t *testing.T) {
	client := newApp(t, laraveltest.FakeDisk())
	test := livewiretest.Test(t, client, "uploader").
		Upload("photo", webtest.File{Name: "pic.png", Content: tinyPNG(t)})
	value := test.Get("photo").(string)
	filename := strings.SplitN(strings.TrimPrefix(value, "livewire-file:"), ":", 2)[1]
	client.Get("/livewire/preview-file/" + filename).AssertUnauthorized()
	signed := client.TemporarySignedRoute("livewire.preview-file", 60e9, "filename", filename)
	client.Get(signed).AssertOK().AssertHeaderContains("Content-Type", "image/png")
}

func TestMakeLivewireWritesAComponent(t *testing.T) {
	dir := t.TempDir()
	client := newApp(t, laraveltest.Env(map[string]string{"APP_BASE_PATH": dir}))

	client.Command("make:livewire posts.create-form").AssertSuccessful()
	source, err := os.ReadFile(filepath.Join(dir, "components", "posts_create_form.go"))
	if err != nil || !strings.Contains(string(source), "type PostsCreateForm struct") {
		t.Fatalf("component = %s, %v", source, err)
	}
	if _, err := os.Stat(filepath.Join(dir, "resources", "views", "livewire", "posts", "create-form.html")); err != nil {
		t.Fatal(err)
	}
	list, _ := os.ReadFile(filepath.Join(dir, "components", "components.go"))
	if !strings.Contains(string(list), `livewire.Define[PostsCreateForm]("posts.create-form"),`) {
		t.Fatalf("components.go = %s", list)
	}

	client.Command("make:livewire --inline --test Counter").AssertSuccessful()
	list, _ = os.ReadFile(filepath.Join(dir, "components", "components.go"))
	if !strings.Contains(string(list), `livewire.Define[Counter]("counter"),`) || !strings.Contains(string(list), "PostsCreateForm") {
		t.Fatalf("components.go = %s", list)
	}
	inline, _ := os.ReadFile(filepath.Join(dir, "components", "counter.go"))
	if !strings.Contains(string(inline), "func (c *Counter) Template() string") {
		t.Fatalf("inline component = %s", inline)
	}
	if _, err := os.Stat(filepath.Join(dir, "components", "counter_test.go")); err != nil {
		t.Fatal(err)
	}

	client.Command("make:livewire counter").AssertFailed()
	client.Command("make:livewire 1bad").AssertFailed()
}

func TestStartupRejectsBadComponents(t *testing.T) {
	cases := map[string][]livewire.Definition{
		"must be lowercase": {livewire.Define[Counter]("Counter")},
		"two components":    {livewire.Define[Counter]("counter"), livewire.Define[Counter]("counter")},
		"no constructor":    {{Name: "empty"}},
	}
	for want, defs := range cases {
		err := startError(defs)
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("got %v, want an error containing %q", err, want)
		}
	}
}

func tinyPNG(t *testing.T) []byte {
	t.Helper()
	var buf bytes.Buffer
	if err := png.Encode(&buf, image.NewGray(image.Rect(0, 0, 1, 1))); err != nil {
		t.Fatal(err)
	}

	return buf.Bytes()
}

func TestUploadsReadBackStoreAndPreview(t *testing.T) {
	client := newApp(t, laraveltest.FakeDisk())
	png := tinyPNG(t)
	test := livewiretest.Test(t, client, "uploader").
		Upload("photo", webtest.File{Name: "Pic.PNG", Content: png}).
		Call("inspect").
		AssertSet("info", fmt.Sprintf("%s|%s|image/png|png|true", png, png))
	stored, _ := test.Get("stored").(string)
	if !strings.HasPrefix(stored, "kept/") || !strings.HasSuffix(stored, ".png") {
		t.Fatalf("stored at %q", stored)
	}
	if got, err := storage.From(client.Context()).Get(client.Context(), stored); err != nil || !bytes.Equal(got, png) {
		t.Fatalf("stored file = %q, %v", got, err)
	}

	// Only images, audio, and video can be previewed.
	livewiretest.Test(t, client, "uploader").
		Upload("photo", webtest.File{Name: "notes.txt", Content: []byte("text")}).
		Call("inspect").
		AssertStatus(500)
}

func TestPreviewsOfMissingOrUnsafeFilesAreNotFound(t *testing.T) {
	client := newApp(t, laraveltest.FakeDisk())
	client.Get(client.TemporarySignedRoute("livewire.preview-file", 60e9, "filename", "missing.png")).AssertNotFound()
	client.Get(client.TemporarySignedRoute("livewire.preview-file", 60e9, "filename", "notes.txt")).AssertNotFound()
}
