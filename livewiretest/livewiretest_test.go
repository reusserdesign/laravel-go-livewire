package livewiretest_test

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"testing/fstest"

	laravel "go.laravel.com"
	"go.laravel.com/config"
	"go.laravel.com/laraveltest"
	"go.laravel.com/routing"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"
	"go.laravel.com/webtest"

	livewire "github.com/reusserdesign/laravel-go-livewire"
	"github.com/reusserdesign/laravel-go-livewire/livewiretest"
)

// Widget exercises everything a test asserts on.
type Widget struct {
	livewire.Component
	Name   string                      `json:"name"`
	Count  int                         `json:"count"`
	Open   bool                        `json:"open"`
	Price  float64                     `json:"price"`
	Tags   []string                    `json:"tags"`
	Scores map[string]int              `json:"scores"`
	Heard  string                      `json:"heard"`
	Photo  *livewire.TemporaryUpload   `json:"photo"`
	Photos []*livewire.TemporaryUpload `json:"photos"`
}

func (c *Widget) Rules() validation.Rules {
	return validation.For(c, rule.Field(&c.Name, rule.Required))
}

func (c *Widget) Listeners() map[string]string {
	return map[string]string{"ping": "Pong", "named": "Named"}
}

func (c *Widget) Template() string {
	return `<div><h1>{{.Name}}</h1><p>Count: {{.Count}}</p><ol>{{range .Tags}}<li>{{.}}</li>{{end}}</ol>{{with .Photo}}<span>{{.Name}}</span>{{end}}{{range .Photos}}<em>{{.Name}}</em>{{end}}{{with error "name"}}<small>{{.}}</small>{{end}}</div>`
}

func (c *Widget) Save(ctx context.Context) error { return c.Validate(ctx) }

func (c *Widget) Add(a, b int) int { return a + b }

func (c *Widget) Increment() { c.Count++ }

func (c *Widget) Go() { c.Redirect("/done") }

func (c *Widget) GoHome() error { return c.RedirectRoute("home") }

func (c *Widget) Notify() {
	c.Dispatch("saved", livewire.Params{"id": 7, "name": c.Name}).To("list")
	c.Dispatch("moved", 1, "two")
	c.Js("console.log($wire.count)")
}

func (c *Widget) Pong(who string) { c.Heard = who }

func (c *Widget) Named(event struct {
	Who string `json:"who"`
}) {
	c.Heard = "named " + event.Who
}

func (c *Widget) Forbid() error { return web.Errorf(403, "No.") }

func (c *Widget) Unauthorized() error { return web.Errorf(401, "Log in.") }

func (c *Widget) Missing() error { return web.Errorf(404, "Gone.") }

func newApp(t testing.TB, with ...laraveltest.Option) *laraveltest.Client {
	t.Helper()

	return laraveltest.New(t, laravel.Options{
		Packages: []laravel.Package{livewire.New(livewire.Components(livewire.Define[Widget]("widget")))},
		Views:    fstest.MapFS{},
		Routes: laravel.Routes{
			Web: func(route *routing.Router, _ *config.Config) {
				route.Get("/", func(*web.Request) *web.Response { return web.Text("home") }).Name("home")
			},
		},
	}, append([]laraveltest.Option{laraveltest.FakeDisk()}, with...)...)
}

// recorder is a testing.TB that collects failures instead of failing, so the
// tests below can check that assertions fail when they should.
type recorder struct {
	*testing.T
	failures []string
}

func (r *recorder) Helper() {}

func (r *recorder) Errorf(format string, args ...any) {
	r.failures = append(r.failures, fmt.Sprintf(format, args...))
}

func (r *recorder) Fatalf(format string, args ...any) { r.Errorf(format, args...) }

// expectFailure runs steps against a recorder and checks they failed with a
// message containing want.
func expectFailure(t *testing.T, want string, steps func(r *recorder)) {
	t.Helper()
	r := &recorder{T: t}
	steps(r)
	for _, f := range r.failures {
		if strings.Contains(f, want) {
			return
		}
	}
	t.Errorf("no failure containing %q; got %q", want, r.failures)
}

func TestStateAssertions(t *testing.T) {
	test := livewiretest.Test(t, newApp(t), "widget", livewire.Params{"name": "Tom & Jerry"})
	// The mounted HTML carries the snapshot, which HTML leaves out unless
	// asked for it.
	if strings.Contains(test.HTML(), "wire:snapshot") || !strings.Contains(test.HTML(true), "wire:snapshot") {
		t.Error("HTML should leave out the snapshot unless asked for it")
	}
	test.AssertOK().
		AssertSet("name", "Tom & Jerry").
		AssertNotSet("name", "Jerry").
		AssertSee("Tom & Jerry", "Count: 0").
		AssertSeeHTML("<h1>Tom &amp; Jerry</h1>").
		AssertDontSeeHTML("<h2>").
		AssertDontSee("Spike").
		AssertSeeInOrder("Tom", "Count").
		SetMany(map[string]any{"tags": []string{"a", "b"}, "scores": map[string]int{"x": 1}, "price": 1.5}).
		AssertCount("tags", 2).
		AssertCount("scores", 1).
		AssertSet("tags.1", "b").
		AssertSet("scores.x", 1).
		AssertSet("price", 1.5).
		AssertSetStrict("tags", []string{"a", "b"}).
		AssertSeeInOrder("a", "b").
		Toggle("open").
		AssertSet("open", true).
		Call("increment").
		Refresh().
		AssertSee("Count: 1")

	if test.ID() == "" {
		t.Error("the component has no ID")
	}
	if test.Get("count") != int64(1) || test.Get("price") != 1.5 || test.Get("tags.9") != nil || test.Get("nope.x") != nil {
		t.Errorf("Get returned count %#v, price %#v", test.Get("count"), test.Get("price"))
	}
	if _, ok := test.Effects()["html"]; !ok {
		t.Errorf("effects = %v", test.Effects())
	}
}

func TestStateAssertionsFail(t *testing.T) {
	app := newApp(t)
	widget := func(r *recorder) *livewiretest.Testable {
		return livewiretest.Test(r, app, "widget", livewire.Params{"name": "Tom"})
	}
	expectFailure(t, `doesn't show "Jerry"`, func(r *recorder) { widget(r).AssertSee("Jerry") })
	expectFailure(t, `shows "Tom"`, func(r *recorder) { widget(r).AssertDontSee("Tom") })
	expectFailure(t, `doesn't contain the markup`, func(r *recorder) { widget(r).AssertSeeHTML("<h2>") })
	expectFailure(t, `contains the markup`, func(r *recorder) { widget(r).AssertDontSeeHTML("<h1>") })
	expectFailure(t, `after the texts before it`, func(r *recorder) { widget(r).AssertSeeInOrder("Count", "Tom") })
	expectFailure(t, `widget.name is "Tom", want "Jerry"`, func(r *recorder) { widget(r).AssertSet("name", "Jerry") })
	expectFailure(t, `has no property "nope"`, func(r *recorder) { widget(r).AssertSet("nope", 1) })
	expectFailure(t, `widget.name is "Tom"`, func(r *recorder) { widget(r).AssertNotSet("name", "Tom") })
	expectFailure(t, `widget.count is`, func(r *recorder) { widget(r).AssertSetStrict("count", "0") })
	expectFailure(t, `has -1 items, want 1`, func(r *recorder) { widget(r).AssertCount("name", 1) })
	expectFailure(t, `got status 200 from widget, want 403`, func(r *recorder) { widget(r).AssertForbidden() })
	expectFailure(t, `mounting missing failed with status`, func(r *recorder) { livewiretest.Test(r, app, "missing") })
}

func TestStatusAssertions(t *testing.T) {
	app := newApp(t)
	livewiretest.Test(t, app, "widget").Call("forbid").AssertForbidden()
	livewiretest.Test(t, app, "widget").Call("unauthorized").AssertUnauthorized()
	livewiretest.Test(t, app, "widget").Call("missing").AssertNotFound()
}

// A failed request that no assertion looks at fails the test, both at the
// next assertion and when the test ends.
func TestUncheckedFailuresFailTheTest(t *testing.T) {
	app := newApp(t)
	expectFailure(t, "the last request to widget failed with status 403", func(r *recorder) {
		livewiretest.Test(r, app, "widget").Call("forbid").AssertSee("Count")
	})

	r := &recorder{T: t}
	t.Run("unchecked", func(t *testing.T) {
		r.T = t
		livewiretest.Test(r, app, "widget").Call("forbid")
	})
	if len(r.failures) != 1 || !strings.Contains(r.failures[0], "no assertion checked it") {
		t.Errorf("failures = %q", r.failures)
	}

	// Every assertion that reads the response checks first.
	for name, assert := range map[string]func(*livewiretest.Testable){
		"AssertDontSee":         func(tb *livewiretest.Testable) { tb.AssertDontSee("x") },
		"AssertSeeHTML":         func(tb *livewiretest.Testable) { tb.AssertSeeHTML("x") },
		"AssertDontSeeHTML":     func(tb *livewiretest.Testable) { tb.AssertDontSeeHTML("x") },
		"AssertSeeInOrder":      func(tb *livewiretest.Testable) { tb.AssertSeeInOrder("x") },
		"AssertSet":             func(tb *livewiretest.Testable) { tb.AssertSet("x", 1) },
		"AssertNotSet":          func(tb *livewiretest.Testable) { tb.AssertNotSet("x", 1) },
		"AssertCount":           func(tb *livewiretest.Testable) { tb.AssertCount("x", 1) },
		"AssertDispatched":      func(tb *livewiretest.Testable) { tb.AssertDispatched("x") },
		"AssertDispatchedTo":    func(tb *livewiretest.Testable) { tb.AssertDispatchedTo("x", "y") },
		"AssertNotDispatched":   func(tb *livewiretest.Testable) { tb.AssertNotDispatched("x") },
		"AssertRedirect":        func(tb *livewiretest.Testable) { tb.AssertRedirect() },
		"AssertNoRedirect":      func(tb *livewiretest.Testable) { tb.AssertNoRedirect() },
		"AssertHasErrors":       func(tb *livewiretest.Testable) { tb.AssertHasErrors() },
		"AssertHasErrorMessage": func(tb *livewiretest.Testable) { tb.AssertHasErrorMessage("x", "y") },
		"AssertHasNoErrors":     func(tb *livewiretest.Testable) { tb.AssertHasNoErrors() },
		"AssertReturned":        func(tb *livewiretest.Testable) { tb.AssertReturned(1) },
		"AssertJs":              func(tb *livewiretest.Testable) { tb.AssertJs("x") },
	} {
		r := &recorder{T: t}
		assert(livewiretest.Test(r, app, "widget").Call("forbid"))
		if len(r.failures) != 1 || !strings.Contains(r.failures[0], "status 403") {
			t.Errorf("%s: failures = %q", name, r.failures)
		}
	}
}

func TestEventAndEffectAssertions(t *testing.T) {
	app := newApp(t)
	livewiretest.Test(t, app, "widget", livewire.Params{"name": "Tom"}).
		Call("notify").
		AssertDispatched("saved").
		AssertDispatched("saved", livewire.Params{"id": 7}).
		AssertDispatched("moved", 1, "two").
		AssertDispatchedTo("list", "saved").
		AssertNotDispatched("deleted").
		AssertJs("console.log($wire.count)").
		Call("add", 2, 3).
		AssertReturned(5).
		Dispatch("ping", "Jerry").
		AssertSet("heard", "Jerry").
		Dispatch("named", livewire.Params{"who": "Spike"}).
		AssertSet("heard", "named Spike").
		Dispatch("ping").
		AssertSet("heard", "")

	widget := func(r *recorder) *livewiretest.Testable {
		return livewiretest.Test(r, app, "widget", livewire.Params{"name": "Tom"}).Call("notify")
	}
	expectFailure(t, `didn't dispatch "saved" with [map[id:8]]`, func(r *recorder) { widget(r).AssertDispatched("saved", livewire.Params{"id": 8}) })
	expectFailure(t, `didn't dispatch "moved"`, func(r *recorder) { widget(r).AssertDispatched("moved", 1, "three") })
	expectFailure(t, `didn't dispatch "moved"`, func(r *recorder) { widget(r).AssertDispatched("moved", 1, "two", 3) })
	expectFailure(t, `didn't dispatch "saved" to cart`, func(r *recorder) { widget(r).AssertDispatchedTo("cart", "saved") })
	expectFailure(t, `dispatched "saved"`, func(r *recorder) { widget(r).AssertNotDispatched("saved") })
	expectFailure(t, `didn't evaluate "alert()"`, func(r *recorder) { widget(r).AssertJs("alert()") })
	expectFailure(t, `returned 5, want 6`, func(r *recorder) { widget(r).Call("add", 2, 3).AssertReturned(6) })
	expectFailure(t, `returned nothing`, func(r *recorder) {
		livewiretest.Test(r, app, "widget").AssertReturned(1)
	})
}

func TestRedirectAssertions(t *testing.T) {
	app := newApp(t)
	livewiretest.Test(t, app, "widget").
		AssertNoRedirect().
		Call("go").
		AssertRedirect().
		AssertRedirect("/done").
		Call("goHome").
		AssertRedirectToRoute("home")

	expectFailure(t, `didn't redirect`, func(r *recorder) { livewiretest.Test(r, app, "widget").AssertRedirect() })
	expectFailure(t, `redirected to "/done", want "/elsewhere"`, func(r *recorder) {
		livewiretest.Test(r, app, "widget").Call("go").AssertRedirect("/elsewhere")
	})
	expectFailure(t, `redirected to "/done"`, func(r *recorder) {
		livewiretest.Test(r, app, "widget").Call("go").AssertNoRedirect()
	})
}

func TestValidationAssertions(t *testing.T) {
	app := newApp(t)
	test := livewiretest.Test(t, app, "widget").
		AssertHasNoErrors().
		Call("save").
		AssertHasErrors().
		AssertHasErrors("name").
		AssertHasErrorMessage("name", "The name field is required.").
		AssertHasNoErrors("count").
		AssertSee("The name field is required.")
	if got := test.Errors(); len(got["name"]) != 1 {
		t.Errorf("Errors() = %v", got)
	}
	test.Set("name", "Tom").Call("save").AssertHasNoErrors()

	failing := func(r *recorder) *livewiretest.Testable { return livewiretest.Test(r, app, "widget").Call("save") }
	expectFailure(t, `has no validation errors`, func(r *recorder) { livewiretest.Test(r, app, "widget").AssertHasErrors() })
	expectFailure(t, `has no validation error for "count"`, func(r *recorder) { failing(r).AssertHasErrors("count") })
	expectFailure(t, `has no error "Wrong." for "name"`, func(r *recorder) { failing(r).AssertHasErrorMessage("name", "Wrong.") })
	expectFailure(t, `has validation errors: map[name:`, func(r *recorder) { failing(r).AssertHasNoErrors() })
	expectFailure(t, `has validation errors for "name"`, func(r *recorder) { failing(r).AssertHasNoErrors("name") })
}

func TestUploads(t *testing.T) {
	app := newApp(t)
	livewiretest.Test(t, app, "widget").
		Upload("photo", webtest.File{Name: "me.png", Content: []byte("png")}).
		AssertDispatched("upload:finished").
		AssertSee("me.png").
		Upload("photos", webtest.File{Name: "a.txt", Content: []byte("a")}, webtest.File{Name: "b.txt", Content: []byte("b")}).
		AssertSee("a.txt", "b.txt")

	// An upload the endpoint refuses comes back as a validation error.
	small := newApp(t, laraveltest.Env(map[string]string{"LIVEWIRE_TEMPORARY_FILE_UPLOAD_MAX_SIZE": "1"}))
	livewiretest.Test(t, small, "widget").
		Upload("photo", webtest.File{Name: "big.png", Content: make([]byte, 4096)}).
		AssertDispatched("upload:errored").
		AssertHasErrorMessage("photo", "The photo field must not be greater than 1 kilobytes.")

	// Uploading to a property that doesn't exist fails at the first step.
	livewiretest.Test(t, app, "widget").
		Upload("nope", webtest.File{Name: "a.txt", Content: []byte("a")}).
		AssertStatus(500)
}
