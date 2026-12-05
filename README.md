# Livewire for Laravel for Go

Full-stack components for [Laravel for Go](https://go.laravel.com), after [Laravel Livewire](https://github.com/livewire/livewire): Go structs whose exported fields are kept in sync with the browser, whose exported methods the browser calls, and whose views re-render on every change, without writing JavaScript.

The package speaks Livewire's own wire protocol (signed snapshots, the update endpoint, effects), so the official `livewire.js` client (v4.4.11, MIT, vendored unchanged in `dist/`) drives it as it drives a PHP application: `wire:click`, `wire:model` and its modifiers, `wire:submit`, `wire:loading`, `wire:poll`, `wire:navigate`, `$wire`, Alpine, events, and file uploads all work.

## Install

```shell
go get github.com/reusserdesign/laravel-go-livewire
```

Write a component: a struct that embeds `livewire.Component`.

```go
package components

import livewire "github.com/reusserdesign/laravel-go-livewire"

type Counter struct {
	livewire.Component
	Count int `json:"count"`
}

func (c *Counter) Increment() { c.Count++ }
```

```html
<!-- resources/views/livewire/counter.html -->
<div>
    <h1>{{.Count}}</h1>
    <button wire:click="increment">+</button>
</div>
```

Register it when you install the package in `bootstrap/app.go`:

```go
import livewire "github.com/reusserdesign/laravel-go-livewire"

Packages: []laravel.Package{
	livewire.New(livewire.Components(components.All...)),
},
```

where `components.All` is a `[]livewire.Definition` such as `livewire.Define[Counter]("counter")` (`make:livewire` keeps the list for you). Render it in any view, or serve it as a page:

```html
{{livewire "counter"}}
{{livewire "counter" "count" 5 "key" .ID}}
```

```go
route.Get("/counter", livewire.Page("counter"))
livewire.Route(route, "/posts/{post}", "posts.show") // route parameters become mount parameters
```

The styles and script are injected into every HTML page that renders a component; call `{{livewireStyles}}` and `{{livewireScripts}}` (or `{{livewireScriptConfig}}` when you bundle `livewire.js` yourself) to place them by hand.

## Components

| Livewire | Here |
| --- | --- |
| Public properties | Exported fields. The wire name is the `wire` tag, else the `json` tag, else the field name, so validation errors line up with `wire:model`. `json:"-"` or `wire:"-"` leaves a field out. |
| `#[Locked]` | `wire:",locked"` |
| Actions | Exported methods. `wire:click="save"` calls `Save`. An optional first `context.Context` receives the request; parameters are converted from JSON; return nothing, a value (sent back as `returns`), an error, or both. |
| `render()` / view | `Render(ctx) (template.HTML, error)`, else `Template() string` (inline html/template), else `View() string`, else the view `livewire.<name>`. Templates receive the component, so `{{.Total}}` calls a method. |
| `#[Computed]` | Any method templates call; `livewire.Memo(&c.Component, "key", fn)` caches it for the request. |
| `mount`, `boot`, `booted`, `hydrate`, `dehydrate`, `updating`, `updated`, `rendering`, `rendered`, `exception` | Optional interfaces: `Mounter`, `Booter`, `BootedHook`, `Hydrater`, `Dehydrater`, `UpdatingHook`, `UpdatedHook`, `RenderingHook`, `RenderedHook`, `ExceptionHook`. `UpdatingTitle`/`UpdatedTitle`, `HydrateTitle`/`DehydrateTitle`, and nested `UpdatedFormTitle` are found by name. Mount parameters matching a property are assigned before `Mount`. |
| `$this->validate()`, `validateOnly()`, `addError()`, `resetErrorBag()` | `c.Validate(ctx)`, `c.ValidateOnly(ctx, field)`, `c.AddError`, `c.ResetErrorBag`, with the component's `Rules() validation.Rules` from `go.laravel.com/validation`. Return the error from an action and the component renders with its errors; `{{error "title"}}` and `{{errors}}` read them in its view. |
| `$this->dispatch()`, `#[On]`, `$listeners` | `c.Dispatch(name, params...)` with `.To`, `.Self`, `.Ref`, `.El`; `livewire.Params{...}` sends named parameters. `Listeners() map[string]string` maps events to actions (or `$refresh`). |
| `redirect()`, `redirectRoute()`, `redirectIntended()`, `navigate: true` | `c.Redirect`, `c.RedirectRoute`, `c.RedirectIntended`, `c.RedirectNavigate` |
| `skipRender()`, `js()`, `@entangle` | `c.SkipRender()`, `c.Js(expr)`, `{{entangle "open"}}` |
| `$refresh`, `$set`, `$toggle`, `$commit` | Supported |
| `#[Lazy]`, `lazy`, `defer`, `placeholder()` | `Lazy() bool`, the `lazy` / `defer` mount parameters (`"on-load"` too), `Placeholder(ctx)` or `LIVEWIRE_COMPONENT_PLACEHOLDER` |
| `#[Layout]`, `#[Title]` | `Layout() string`, `Title() string`. The layout receives `livewire.PageLayout` and prints `{{.Slot}}`. |
| `WithFileUploads`, `TemporaryUploadedFile` | `*livewire.TemporaryUpload` and `[]*livewire.TemporaryUpload` properties: signed upload URLs, `Store`/`StoreAs` onto a disk, `TemporaryURL` previews, removal, cleanup after a day. It implements `validation.File`, so `rule.File`, `rule.Mimes`, and `rule.Max` check it. |
| Nested components | `{{livewire "name" ...}}` in a component's view. Children keep their own state: on the parent's updates they render as stubs, as in PHP. |
| Dynamic components | `StateHolder`, `MethodCaller`, `ViewDataProvider`, and `RulesProvider`, with `livewire.CallFunc` and `livewire.RenderTemplate`, let a component keep its state and actions outside its own fields and methods, as Volt's functional components do. |
| Synthesizers | Built in for primitives, slices, arrays, maps, structs, pointers, `time.Time`, `json.Marshaler`/`TextMarshaler` types, and uploads. Others implement `livewire.Synthesizer` and go in `Config.Synthesizers`. |

## Configuration

| Variable | Default | |
| --- | --- | --- |
| `LIVEWIRE_PREFIX` | `/livewire` | Path of the endpoints |
| `LIVEWIRE_ASSET_URL` | | Serve `livewire.js` from elsewhere, such as a CDN |
| `LIVEWIRE_INJECT_ASSETS` | `true` | |
| `LIVEWIRE_CSP_SAFE` | `false` | Serve the CSP-safe build |
| `LIVEWIRE_VIEW_PATH` | `livewire` | Where component views live, as dotted view names |
| `LIVEWIRE_LAYOUT` | `layouts.app` | Full-page layout; a minimal built-in one is used when the view is missing |
| `LIVEWIRE_COMPONENT_PLACEHOLDER` | | View lazy components show while they load |
| `LIVEWIRE_CLASS_PATH` | `components` | Where `make:livewire` writes components |
| `LIVEWIRE_RENDER_ON_REDIRECT` | `false` | |
| `LIVEWIRE_NAVIGATE_SHOW_PROGRESS_BAR`, `LIVEWIRE_NAVIGATE_PROGRESS_BAR_COLOR` | `true`, `#2299dd` | |
| `LIVEWIRE_RELEASE_TOKEN` | `a` | |
| `LIVEWIRE_PAYLOAD_MAX_SIZE`, `_MAX_NESTING_DEPTH`, `_MAX_CALLS`, `_MAX_COMPONENTS` | `1048576`, `10`, `50`, `200` | Update request limits |
| `LIVEWIRE_TEMPORARY_FILE_UPLOAD_DISK` | default disk | |
| `LIVEWIRE_TEMPORARY_FILE_UPLOAD_DIRECTORY` | `livewire-tmp` | |
| `LIVEWIRE_TEMPORARY_FILE_UPLOAD_MAX_SIZE` | `12288` | Kilobytes |
| `LIVEWIRE_TEMPORARY_FILE_UPLOAD_MAX_UPLOAD_TIME` | `5` | Minutes a signed upload URL lasts |
| `LIVEWIRE_TEMPORARY_FILE_UPLOAD_CLEANUP` | `true` | |

Snapshots are signed with HMAC-SHA256 under `APP_KEY`, as in PHP; a tampered snapshot gets a `419`.

## Routes and commands

| Method | URI | Name | |
| --- | --- | --- | --- |
| POST | `/livewire/update` | `livewire.update` | Web group (session, CSRF). Requires `X-Livewire` and a JSON body, else `404`. |
| GET | `/livewire/livewire.js`, `/livewire/livewire.min.js` | `livewire.script`, `livewire.script.min` | No middleware |
| GET | `/livewire/livewire.min.js.map`, `/livewire/livewire.csp.min.js.map` | `livewire.map`, `livewire.map.csp` | |
| POST | `/livewire/upload-file` | `livewire.upload-file` | Signed |
| GET | `/livewire/preview-file/{filename}` | `livewire.preview-file` | Signed |
| POST | `/livewire/testing/mount` | `livewire.testing.mount` | Only when `APP_ENV=testing`, for `livewiretest` |

`laravel make:livewire posts.create` (alias `livewire:make`) writes `components/posts_create.go`, `resources/views/livewire/posts/create.html`, and adds `livewire.Define[PostsCreate]("posts.create")` to `components.All`. `--inline` puts the template in the Go file, `--test` adds a test, `--force` overwrites.

## Differences from PHP

- Go has no Blade: views are `html/template`. `@livewire('x', [...])` and `<livewire:x />` are `{{livewire "x" "param" value}}`; `@error` is `{{with error "field"}}`; `$slot` in layouts is `{{.Slot}}`. Inline templates get Laravel's built-in view helpers and Livewire's, but not application `ViewFuncs`.
- Go has no attributes, so `#[Locked]`, `#[Computed]`, `#[Lazy]`, `#[Layout]`, `#[Title]`, `#[On]` become struct tags, `Memo`, and small interfaces. There is no `#[Validate]` on properties and no `#[Url]` query-string binding; call `ValidateOnly` from an `Updated` hook for real-time validation.
- Go reflection has no parameter names, so named event parameters reach a listener that takes one struct or map whole, and other listeners positionally, in the order they were sent.
- Endpoints live under `/livewire` (Livewire 3's paths) rather than Livewire 4's `/livewire-{hash}`; set `LIVEWIRE_PREFIX` to change it.
- Mount parameters that arrive over JSON (from tests and lazy loads) and from routes are JSON values and strings; read them with `Params.Int`, `Params.String`, and `Params.Bool`.
- Not ported: islands, slots, reactive props (`#[Reactive]`), `wire:model` on child components (`#[Modelable]`), form objects as a separate type (a nested struct with its own fields works), streaming, file downloads, S3 direct uploads, pagination, persistent middleware, and single/multi-file component compilation.

## Testing

`livewiretest` mirrors `Livewire::test()`, driving the real endpoints over the wire protocol:

```go
func TestCreatingAPost(t *testing.T) {
	livewiretest.Test(t, tests.New(t), "posts.create").
		Call("save").
		AssertHasErrors("title").
		Set("title", "Hello").
		Call("save").
		AssertHasNoErrors().
		AssertDispatched("post-created", livewire.Params{"title": "Hello"}).
		AssertRedirect("/posts")
}
```

It offers `Set`, `SetMany`, `Toggle`, `Call`, `Refresh`, `Dispatch`, `Upload`, and `AssertSee`, `AssertDontSee`, `AssertSeeHTML`, `AssertSeeInOrder`, `AssertSet`, `AssertNotSet`, `AssertCount`, `AssertDispatched`, `AssertDispatchedTo`, `AssertNotDispatched`, `AssertRedirect`, `AssertRedirectToRoute`, `AssertNoRedirect`, `AssertHasErrors`, `AssertHasErrorMessage`, `AssertHasNoErrors`, `AssertReturned`, `AssertJs`, and `AssertStatus` (`AssertForbidden`, ...). A failed request that no status assertion checks fails the test.

Run the package's own tests with:

```shell
go test -race ./...
```

## License

MIT. `livewire.js` in `dist/` is Livewire's, under its MIT license in `dist/LICENSE.md`.
