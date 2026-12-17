package livewire_test

import (
	"slices"
	"strings"
	"testing"

	"go.laravel.com/laraveltest"

	"github.com/reusserdesign/laravel-go-livewire/livewiretest"

	livewire "github.com/reusserdesign/laravel-go-livewire"
)

func TestCounterMountsAndIncrements(t *testing.T) {
	livewiretest.Test(t, newApp(t), "counter").
		AssertSet("count", 0).
		AssertSee("Count: 0").
		Call("increment").
		AssertSet("count", 1).
		AssertSee("Count: 1", "Double: 2").
		Call("incrementBy", 5).
		AssertSet("count", 6)
}

func TestMountParamsSetMatchingProperties(t *testing.T) {
	livewiretest.Test(t, newApp(t), "counter", livewire.Params{"count": 4}).
		AssertSet("count", 4).
		AssertSee("Count: 4")
}

func TestMountReceivesParams(t *testing.T) {
	livewiretest.Test(t, newApp(t), "counter", livewire.Params{"start": 10}).
		AssertSet("count", 10)
}

func TestSetConvertsInputToThePropertyType(t *testing.T) {
	livewiretest.Test(t, newApp(t), "counter").
		Set("count", "12").
		AssertSet("count", 12).
		Set("count", "").
		AssertSet("count", 0).
		Set("count", 3.0).
		AssertSet("count", 3)
}

func TestSetUnknownPropertyFails(t *testing.T) {
	livewiretest.Test(t, newApp(t), "counter").
		Set("missing", 1).
		AssertStatus(500)
}

func TestMagicActions(t *testing.T) {
	livewiretest.Test(t, newApp(t), "counter").
		Call("$set", "count", 8).
		AssertSet("count", 8).
		Refresh().
		AssertSee("Count: 8").
		Call("$commit").
		AssertOK()

	livewiretest.Test(t, newApp(t), "effects").
		Toggle("open").
		AssertSet("open", true).
		Toggle("open").
		AssertSet("open", false)
}

func TestValidationErrorsRenderAndPersist(t *testing.T) {
	livewiretest.Test(t, newApp(t), "posts.create").
		Call("save").
		AssertHasErrors("title", "body").
		AssertHasErrorMessage("title", "The title field is required.").
		AssertSee("The title field is required.").
		AssertSet("saved", false).
		AssertNotDispatched("post-created").
		Refresh().
		AssertHasErrors("title").
		Set("title", "Hello World").
		Set("body", "Long enough").
		Call("save").
		AssertHasNoErrors().
		AssertSet("saved", true).
		AssertSee("Saved!").
		AssertDispatched("post-created", livewire.Params{"title": "Hello World"}).
		AssertDispatchedTo("dashboard", "post-created")
}

func TestValidateOnlyKeepsOtherErrors(t *testing.T) {
	livewiretest.Test(t, newApp(t), "posts.create").
		Call("save").
		AssertHasErrors("title", "body").
		Set("title", "Fixed").
		Call("checkTitle").
		AssertHasNoErrors("title").
		AssertHasErrors("body")
}

func TestUpdatedHookRunsForTheProperty(t *testing.T) {
	livewiretest.Test(t, newApp(t), "posts.create").
		Set("title", "My First Post").
		AssertSet("slug", "my-first-post").
		AssertSee("Slug: my-first-post")
}

func TestLockedPropertiesRejectUpdates(t *testing.T) {
	livewiretest.Test(t, newApp(t), "posts.create", livewire.Params{"authorId": 7}).
		AssertSet("authorId", 7).
		Set("authorId", 8).
		AssertStatus(500).
		AssertSet("authorId", 7)
}

func TestRedirect(t *testing.T) {
	livewiretest.Test(t, newApp(t), "posts.create").
		AssertNoRedirect().
		SetMany(map[string]any{"title": "Title", "body": "Body text"}).
		Call("saveAndRedirect").
		AssertRedirect("/posts")
}

func TestActionErrorsBecomeResponses(t *testing.T) {
	livewiretest.Test(t, newApp(t), "posts.create").
		Call("forbidden").
		AssertForbidden()
}

func TestExceptionHookHandlesErrors(t *testing.T) {
	livewiretest.Test(t, newApp(t), "effects").
		Call("handled").
		AssertOK().
		AssertSet("open", true).
		Call("fail").
		AssertStatus(500)
}

func TestProtectedMethodsAreNotCallable(t *testing.T) {
	app := newApp(t)
	for _, method := range []string{"mount", "boot", "hydrate", "render", "template", "dehydrate", "updatedName", "reset", "validate", "dispatch", "redirect", "livewireCall", "iD"} {
		livewiretest.Test(t, app, "lifecycle").Call(method).AssertStatus(500)
	}
	livewiretest.Test(t, app, "lifecycle").Call("clearLog").AssertOK().AssertSet("log", []string{"rendering", "dehydrate"})
}

func TestLifecycleHooksRunInOrder(t *testing.T) {
	test := livewiretest.Test(t, newApp(t), "lifecycle").
		AssertSet("log", []string{"boot", "mount", "booted", "rendering", "dehydrate"}).
		Call("clearLog").
		Set("name", "Taylor")
	test.AssertSet("log", []string{
		"rendering", "dehydrate",
		"boot", "hydrate", "booted",
		"updating:name", "updatingName:Taylor",
		"updated:name", "updatedName:Taylor",
		"rendering", "dehydrate",
	})
}

func TestEventsReachListeners(t *testing.T) {
	livewiretest.Test(t, newApp(t), "dashboard").
		Dispatch("post-created", livewire.Params{"title": "First"}).
		AssertSet("posts", []string{"First"}).
		AssertSee("First").
		Dispatch("reset-posts", "spring cleaning").
		AssertSet("posts", []string{"cleared: spring cleaning"}).
		Dispatch("refresh").
		AssertOK().
		Dispatch("unknown").
		AssertStatus(500)
}

func TestListenersAreSentOnMount(t *testing.T) {
	test := livewiretest.Test(t, newApp(t), "dashboard")
	listeners, _ := test.Effects()["listeners"].([]any)
	if len(listeners) != 3 {
		t.Fatalf("listeners effect = %v", test.Effects()["listeners"])
	}
}

func TestJsDispatchAndSkipRender(t *testing.T) {
	test := livewiretest.Test(t, newApp(t), "effects").
		Call("notify").
		AssertJs("alert('hi')").
		AssertDispatched("notified", 1, "two")
	if _, ok := test.Effects()["html"]; ok {
		t.Fatal("SkipRender still sent html")
	}
	dispatches := test.Effects()["dispatches"].([]any)
	if self, _ := dispatches[0].(map[string]any)["self"].(bool); !self {
		t.Fatalf("event isn't self-dispatched: %v", dispatches[0])
	}
}

func TestEntangle(t *testing.T) {
	test := livewiretest.Test(t, newApp(t), "effects")
	test.AssertSeeHTML("window.Livewire.find(&#39;" + test.ID() + "&#39;).entangle(&#39;open&#39;)")
}

func TestReturnsAndArgumentConversion(t *testing.T) {
	livewiretest.Test(t, newApp(t), "types").
		Call("echo", "3", 4, []string{"x", "y"}, map[string]any{"city": "Paris"}).
		AssertReturned(map[string]any{"n": 3, "s": "4", "list": []string{"x", "y"}, "city": "Paris"}).
		Call("variadic", "sum", 1, 2, 3).
		AssertReturned(6)
}

func TestPropertyTypesRoundTrip(t *testing.T) {
	livewiretest.Test(t, newApp(t), "types").
		AssertSet("text", "start").
		AssertSet("tags", []string{"a"}).
		AssertSet("optional", nil).
		AssertSet("when", nil).
		SetMany(map[string]any{
			"int":          "42",
			"float":        "2.5",
			"bool":         "on",
			"text":         7,
			"tags.1":       "b",
			"scores.alice": "10",
			"address.city": "Paris",
			"optional":     5,
			"when":         "2026-12-04T10:30",
			"any":          map[string]any{"deep": []any{1, "x"}},
			"items.0.city": "Lyon",
			"byId.3":       "three",
			"matrix.1":     9,
			"rawName":      "raw",
			"nested.a.2":   4,
		}).
		AssertSet("int", 42).
		AssertSet("float", 2.5).
		AssertSet("bool", true).
		AssertSet("text", "7").
		AssertSet("tags", []string{"a", "b"}).
		AssertSet("scores.alice", 10).
		AssertSet("address", map[string]any{"street": "", "city": "Paris"}).
		AssertSet("optional", 5).
		AssertSet("when", "2026-12-04T10:30:00Z").
		AssertSet("any.deep", []any{1, "x"}).
		AssertSet("items.0.city", "Lyon").
		AssertSet("byId.3", "three").
		AssertSet("matrix", []int{0, 9}).
		AssertSet("rawName", "raw").
		AssertSet("nested.a", []int{0, 0, 4}).
		AssertSee("42|7|Paris").
		Set("tags.0", "__rm__").
		AssertSet("tags", []string{"b"}).
		Set("scores.alice", "__rm__").
		AssertCount("scores", 0).
		Set("optional", "").
		AssertSet("optional", nil).
		Set("when", "").
		AssertSet("when", nil)
}

func TestHiddenFieldsAreNotProperties(t *testing.T) {
	test := livewiretest.Test(t, newApp(t), "types")
	if test.Get("Hidden") != nil || test.Get("-") != nil {
		t.Fatal("a json:\"-\" field became a property")
	}
	test.Set("Hidden", "x").AssertStatus(500)
}

func TestComputedPropertiesAreMemoizedPerRequest(t *testing.T) {
	livewiretest.Test(t, newApp(t), "computed").
		AssertSee("42 42 42").
		AssertSet("calls", 1).
		Refresh().
		AssertSet("calls", 2)
}

func TestUnknownComponent(t *testing.T) {
	client := newApp(t)
	client.WithHeader("Sec-Fetch-Site", "same-origin").
		PostJSON(client.Route("livewire.testing.mount"), map[string]any{"name": "nope"}).
		AssertStatus(500)
}

func TestExtensionPoints(t *testing.T) {
	livewiretest.Test(t, newApp(t), "dynamic").
		AssertSee("Total 0").
		Call("add", "4").
		AssertReturned(4).
		AssertSet("total", 4).
		AssertSee("Total 4").
		Call("missing").
		AssertStatus(500)
}

func TestComponentsKnowThemselves(t *testing.T) {
	livewiretest.Test(t, newApp(t), "navigator").
		AssertSet("info", "navigator|true|true|true").
		Call("describe").
		AssertSet("info", "navigator|true|false|true")
}

func TestRedirects(t *testing.T) {
	app := newApp(t)
	test := livewiretest.Test(t, app, "navigator").
		Call("navigate").
		AssertRedirect("/dashboard")
	if test.Effects()["redirectUsingNavigate"] != true {
		t.Fatalf("effects = %v", test.Effects())
	}
	// A plain redirect after a navigate one isn't a navigate.
	test = livewiretest.Test(t, app, "navigator").Call("intended").AssertRedirect("/fallback")
	if _, ok := test.Effects()["redirectUsingNavigate"]; ok {
		t.Fatalf("effects = %v", test.Effects())
	}

	livewiretest.Test(t, app, "navigator").
		Call("toRoute").
		AssertRedirectToRoute("posts.show", "hello").
		AssertRedirect("/posts/hello")
	livewiretest.Test(t, app, "navigator").Call("toMissingRoute").AssertStatus(500)
}

func TestRedirectIntendedUsesTheSession(t *testing.T) {
	livewiretest.Test(t, newApp(t).WithSession(map[string]any{"url.intended": "/wanted"}), "navigator").
		Call("intended").
		AssertRedirect("/wanted")
}

func TestRedirectsRenderWhenConfigured(t *testing.T) {
	app := newApp(t)
	if _, ok := livewiretest.Test(t, app, "navigator").Call("navigate").Effects()["html"]; ok {
		t.Fatal("a redirecting component rendered")
	}
	app = newApp(t, laraveltest.Env(map[string]string{"LIVEWIRE_RENDER_ON_REDIRECT": "true"}))
	if _, ok := livewiretest.Test(t, app, "navigator").Call("navigate").Effects()["html"]; !ok {
		t.Fatal("LIVEWIRE_RENDER_ON_REDIRECT didn't render the redirecting component")
	}
}

// Only errors on properties persist into the snapshot, as in Livewire.
func TestErrorBagHelpers(t *testing.T) {
	livewiretest.Test(t, newApp(t), "navigator").
		Call("fillErrorBag").
		AssertSet("info", `true true false "Code is wrong." 2`).
		AssertHasErrors("code").
		AssertHasNoErrors("info", "other").
		Call("clearErrors").
		AssertHasNoErrors()
}

func TestThePackageDescribesItself(t *testing.T) {
	client := newApp(t)
	lw := livewire.From(client.Context())
	if !lw.Has("counter") || lw.Has("nope") || !slices.Contains(lw.Names(), "posts.create") || !slices.IsSorted(lw.Names()) {
		t.Fatalf("components = %v", lw.Names())
	}
	if lw.Config().Prefix != "/livewire" || lw.ViewFor("posts.create") != "livewire.posts.create" {
		t.Fatalf("prefix %q, view %q", lw.Config().Prefix, lw.ViewFor("posts.create"))
	}
	script := lw.ScriptConfig(`a"b`)
	if !strings.Contains(script, `"csrf":"a\"b"`) || !strings.Contains(script, `"uri":"/livewire/update"`) || !strings.Contains(script, `"progressBar":""`) {
		t.Fatalf("script config = %s", script)
	}

	quiet := livewire.From(newApp(t, laraveltest.Env(map[string]string{"LIVEWIRE_NAVIGATE_SHOW_PROGRESS_BAR": "false"})).Context())
	if !strings.Contains(quiet.ScriptConfig(""), `"progressBar":"data-no-progress-bar"`) {
		t.Fatalf("script config = %s", quiet.ScriptConfig(""))
	}
}
