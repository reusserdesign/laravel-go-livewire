package livewire_test

import (
	"slices"
	"testing"
	"testing/fstest"

	laravel "go.laravel.com"
	"go.laravel.com/config"
	"go.laravel.com/laraveltest"
	"go.laravel.com/routing"
	"go.laravel.com/web"

	livewire "github.com/reusserdesign/laravel-go-livewire"
)

var testComponents = []livewire.Definition{
	livewire.Define[Counter]("counter"),
	livewire.Define[CreatePost]("posts.create"),
	livewire.Define[Dashboard]("dashboard"),
	livewire.Define[Lifecycle]("lifecycle"),
	livewire.Define[Parent]("parent"),
	livewire.Define[Slow]("slow"),
	livewire.DefineFunc("types", func() *Types { return &Types{Text: "start", Tags: []string{"a"}} }),
	livewire.Define[Computed]("computed"),
	livewire.Define[Uploader]("uploader"),
	livewire.Define[ShowPost]("posts.show"),
	livewire.Define[Effects]("effects"),
	livewire.Define[Dynamic]("dynamic"),
	livewire.Define[Navigator]("navigator"),
}

var testViews = fstest.MapFS{
	"livewire/counter.html": {Data: []byte(`<div>
	<span>Count: {{.Count}}</span>
	<span>Double: {{.Double}}</span>
	<button wire:click="increment">+</button>
</div>`)},
	"home.html": {Data: []byte(`<!DOCTYPE html>
<html>
<head><title>Home</title></head>
<body>
{{livewire "counter" "count" 3}}
</body>
</html>`)},
	"placeholders/spinner.html": {Data: []byte(`<p class="spinner">Hold on, {{.Name}}</p>`)},
	"plain.html":                {Data: []byte(`<!DOCTYPE html><html><head></head><body>No components</body></html>`)},
	"layouts/app.html":          {Data: []byte(`<!DOCTYPE html><html><head><title>{{.Title}}</title></head><body><main>{{.Slot}}</main></body></html>`)},
}

func newApp(t testing.TB, with ...laraveltest.Option) *laraveltest.Client {
	t.Helper()

	return newAppWith(t, livewire.Definition{}, with...)
}

// newAppWith is newApp with one more component, def, that a single test uses.
func newAppWith(t testing.TB, def livewire.Definition, with ...laraveltest.Option) *laraveltest.Client {
	t.Helper()
	components := slices.Clone(testComponents)
	if def.Name != "" {
		components = append(components, def)
	}

	return laraveltest.New(t, laravel.Options{
		Packages: []laravel.Package{livewire.New(livewire.Components(components...))},
		Views:    testViews,
		Routes: laravel.Routes{
			Web: func(route *routing.Router, _ *config.Config) {
				route.View("/home", "home", nil)
				route.View("/plain", "plain", nil)
				livewire.Route(route, "/posts/{post}", "posts.show").Name("posts.show")
				route.Get("/counter", livewire.Page("counter"))
				route.Get("/mounted", func(r *web.Request) *web.Response {
					html, err := livewire.From(r).Mount(r, "counter", livewire.Params{"count": 9})
					if err != nil {
						return web.Fail(err)
					}

					return web.HTML("<!DOCTYPE html><html><head></head><body>" + html + "</body></html>")
				})
			},
		},
	}, with...)
}

// startError returns the error starting an application with defs.
func startError(defs []livewire.Definition) error {
	_, err := laravel.New(laravel.Options{
		Config:   laraveltest.Config(),
		Env:      config.NewEnv(nil),
		Packages: []laravel.Package{livewire.New(livewire.Components(defs...))},
	})

	return err
}
