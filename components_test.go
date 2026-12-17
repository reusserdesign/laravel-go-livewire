package livewire_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"html/template"
	"io"
	"strings"
	"time"

	"go.laravel.com/storage"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	livewire "github.com/reusserdesign/laravel-go-livewire"
)

// Counter renders the view livewire/counter.html.
type Counter struct {
	livewire.Component
	Count int `json:"count"`
}

func (c *Counter) Increment() { c.Count++ }

func (c *Counter) IncrementBy(n int) { c.Count += n }

func (c *Counter) Double() int { return c.Count * 2 }

func (c *Counter) Mount(ctx context.Context, params livewire.Params) error {
	if params.Has("start") {
		c.Count = params.Int("start")
	}

	return nil
}

// CreatePost validates, dispatches, and redirects.
type CreatePost struct {
	livewire.Component
	Title    string `json:"title"`
	Body     string `json:"body"`
	Slug     string `json:"slug"`
	AuthorID int    `json:"authorId" wire:",locked"`
	Saved    bool   `json:"saved"`
}

func (c *CreatePost) Rules() validation.Rules {
	return validation.For(c,
		rule.Field(&c.Title, rule.Required, rule.Max(20)),
		rule.Field(&c.Body, rule.Required, rule.Min(5)),
	)
}

func (c *CreatePost) Template() string {
	return `<form wire:submit="save">
	<input wire:model="title">{{with error "title"}}<span class="error">{{.}}</span>{{end}}
	<textarea wire:model="body"></textarea>{{with error "body"}}<span class="error">{{.}}</span>{{end}}
	<p>Slug: {{.Slug}}</p>
	{{if .Saved}}<p>Saved!</p>{{end}}
</form>`
}

func (c *CreatePost) UpdatedTitle(title string) {
	c.Slug = strings.ReplaceAll(strings.ToLower(title), " ", "-")
}

func (c *CreatePost) Save(ctx context.Context) error {
	if err := c.Validate(ctx); err != nil {
		return err
	}
	c.Saved = true
	c.Dispatch("post-created", livewire.Params{"title": c.Title}).To("dashboard")

	return nil
}

func (c *CreatePost) SaveAndRedirect(ctx context.Context) error {
	if err := c.Save(ctx); err != nil {
		return err
	}
	c.Redirect("/posts")

	return nil
}

func (c *CreatePost) CheckTitle(ctx context.Context) error {
	return c.ValidateOnly(ctx, "title")
}

func (c *CreatePost) Forbidden() error {
	return web.Errorf(403, "Not yours.")
}

// Dashboard listens for events.
type Dashboard struct {
	livewire.Component
	Posts []string `json:"posts"`
}

func (c *Dashboard) Listeners() map[string]string {
	return map[string]string{"post-created": "AddPost", "reset-posts": "ClearPosts", "refresh": "$refresh"}
}

func (c *Dashboard) AddPost(event struct {
	Title string `json:"title"`
}) {
	c.Posts = append(c.Posts, event.Title)
}

func (c *Dashboard) ClearPosts(reason string) {
	c.Posts = []string{"cleared: " + reason}
}

func (c *Dashboard) Template() string {
	return `<ul>{{range .Posts}}<li>{{.}}</li>{{end}}</ul>`
}

// Lifecycle records the hooks Livewire calls.
type Lifecycle struct {
	livewire.Component
	Log  []string `json:"log"`
	Name string   `json:"name"`
}

func (c *Lifecycle) record(hook string) { c.Log = append(c.Log, hook) }

func (c *Lifecycle) Boot(context.Context) error      { c.record("boot"); return nil }
func (c *Lifecycle) Booted(context.Context) error    { c.record("booted"); return nil }
func (c *Lifecycle) Hydrate(context.Context) error   { c.record("hydrate"); return nil }
func (c *Lifecycle) Rendering(context.Context) error { c.record("rendering"); return nil }

func (c *Lifecycle) Mount(context.Context, livewire.Params) error {
	c.record("mount")

	return nil
}

func (c *Lifecycle) Dehydrate(context.Context) error {
	c.record("dehydrate")

	return nil
}

func (c *Lifecycle) Updating(_ context.Context, path string, value any) error {
	c.record("updating:" + path)

	return nil
}

func (c *Lifecycle) Updated(_ context.Context, path string, value any) error {
	c.record("updated:" + path)

	return nil
}

func (c *Lifecycle) UpdatingName(value string) { c.record("updatingName:" + value) }

func (c *Lifecycle) UpdatedName(ctx context.Context, value string) error {
	if ctx == nil {
		return errors.New("no context")
	}
	c.record("updatedName:" + value)

	return nil
}

func (c *Lifecycle) Reset() { c.Log = nil }

func (c *Lifecycle) ClearLog() { c.Log = nil }

func (c *Lifecycle) Template() string {
	return `<div>{{range .Log}}<i>{{.}}</i>{{end}}</div>`
}

// Parent nests counters.
type Parent struct {
	livewire.Component
	Show  bool `json:"show"`
	Times int  `json:"times"`
}

func (c *Parent) Template() string {
	return `<section><h1>Parent {{.Times}}</h1>{{livewire "counter" "count" 5}}{{if .Show}}{{livewire "counter" "key" "second" "count" 7}}{{end}}</section>`
}

func (c *Parent) Bump() { c.Times++ }

// Slow is lazy.
type Slow struct {
	livewire.Component
	Items []string `json:"items"`
	Label string   `json:"label"`
}

func (c *Slow) Lazy() bool { return true }

func (c *Slow) Mount(_ context.Context, params livewire.Params) error {
	c.Items = []string{"one", "two"}

	return nil
}

func (c *Slow) Placeholder(context.Context) (template.HTML, error) {
	return `<div class="skeleton">Loading...</div>`, nil
}

func (c *Slow) Template() string {
	return `<div>{{.Label}}{{range .Items}}<b>{{.}}</b>{{end}}</div>`
}

// Types carries every kind of property.
type Address struct {
	Street string `json:"street"`
	City   string `json:"city"`
}

type Types struct {
	livewire.Component
	Int      int              `json:"int"`
	Float    float64          `json:"float"`
	Bool     bool             `json:"bool"`
	Text     string           `json:"text"`
	Tags     []string         `json:"tags"`
	Scores   map[string]int   `json:"scores"`
	Address  Address          `json:"address"`
	Optional *int             `json:"optional"`
	When     time.Time        `json:"when"`
	Any      any              `json:"any"`
	Items    []Address        `json:"items"`
	ByID     map[int]string   `json:"byId"`
	Matrix   [2]int           `json:"matrix"`
	Hidden   string           `json:"-"`
	Raw      string           `wire:"rawName"`
	Nested   map[string][]int `json:"nested"`
}

func (c *Types) Template() string { return `<div>{{.Int}}|{{.Text}}|{{.Address.City}}</div>` }

func (c *Types) Echo(n int, s string, list []string, addr Address) map[string]any {
	return map[string]any{"n": n, "s": s, "list": list, "city": addr.City}
}

func (c *Types) Variadic(prefix string, nums ...int) int {
	total := 0
	for _, n := range nums {
		total += n
	}

	return total
}

// Computed caches a computed property.
type Computed struct {
	livewire.Component
	Calls int `json:"calls"`
}

func (c *Computed) Total() (int, error) {
	return livewire.Memo(&c.Component, "total", func() (int, error) {
		c.Calls++

		return 42, nil
	})
}

func (c *Computed) Template() string {
	return `<div>{{.Total}} {{.Total}} {{.Total}}</div>`
}

// Uploader takes files.
type Uploader struct {
	livewire.Component
	Photo  *livewire.TemporaryUpload   `json:"photo"`
	Photos []*livewire.TemporaryUpload `json:"photos"`
	Stored string                      `json:"stored"`
	Info   string                      `json:"info"`
}

func (c *Uploader) Rules() validation.Rules {
	return validation.For(c, rule.Field(&c.Photo, rule.Required, rule.Mimes("png", "jpg")))
}

func (c *Uploader) Save(ctx context.Context) error {
	if err := c.Validate(ctx); err != nil {
		return err
	}
	path, err := c.Photo.StoreAs(ctx, storage.From(ctx), "photos", "avatar."+c.Photo.Extension())
	if err != nil {
		return err
	}
	c.Stored = path

	return nil
}

// Inspect reads the photo back every way an action can.
func (c *Uploader) Inspect(ctx context.Context) error {
	body, err := c.Photo.Get(ctx)
	if err != nil {
		return err
	}
	file, err := c.Photo.Open()
	if err != nil {
		return err
	}
	defer file.Close()
	opened, err := io.ReadAll(file)
	if err != nil {
		return err
	}
	stored, err := c.Photo.Store(ctx, storage.From(ctx), "/kept/")
	if err != nil {
		return err
	}
	url, err := c.Photo.TemporaryURL(ctx)
	if err != nil {
		return err
	}
	c.Stored = stored
	c.Info = fmt.Sprintf("%s|%s|%s|%s|%t", body, opened, c.Photo.ContentType(), c.Photo.Extension(), strings.Contains(url, "/livewire/preview-file/"+c.Photo.Filename))

	return nil
}

func (c *Uploader) Template() string {
	return `<div>{{with .Photo}}<span>{{.Name}} {{.Size}}</span>{{end}}{{range .Photos}}<em>{{.Name}}</em>{{end}}{{with error "photo"}}<p class="error">{{.}}</p>{{end}}</div>`
}

// ShowPost is a full-page component.
type ShowPost struct {
	livewire.Component
	Post  string `json:"post"`
	Views int    `json:"views"`
}

func (c *ShowPost) Title() string { return "Post " + c.Post }

func (c *ShowPost) Template() string { return `<article>Showing post {{.Post}}</article>` }

func (c *ShowPost) Mount(ctx context.Context, params livewire.Params) error {
	if c.Post == "secret" {
		c.Redirect("/login")
	}

	return nil
}

// Effects queues browser effects.
type Effects struct {
	livewire.Component
	Open bool `json:"open"`
}

func (c *Effects) Template() string {
	return `<div x-data="{ open: {{entangle "open"}} }">{{if .Open}}open{{end}}</div>`
}

func (c *Effects) Notify() {
	c.Js("alert('hi')")
	c.Dispatch("notified", 1, "two").Self()
	c.SkipRender()
}

func (c *Effects) Fail() error { return errors.New("boom") }

func (c *Effects) Handled() error { return errHandled }

var errHandled = errors.New("handled")

func (c *Effects) Exception(_ context.Context, err error) error {
	if errors.Is(err, errHandled) {
		c.Open = true

		return nil
	}

	return err
}

// DynamicState is the state of Dynamic, which keeps it outside its own
// fields, as Volt's components do.
type DynamicState struct {
	Total int `json:"total"`
}

// Dynamic exercises the extension points.
type Dynamic struct {
	livewire.Component
	state DynamicState
}

func (c *Dynamic) LivewireState() any { return &c.state }

func (c *Dynamic) LivewireCall(ctx context.Context, method string, params []json.RawMessage) (any, bool, error) {
	if method != "add" {
		return nil, false, nil
	}
	result, err := livewire.CallFunc(ctx, func(ctx context.Context, s *DynamicState, n int) int {
		s.Total += n

		return s.Total
	}, []any{&c.state}, params)

	return result, true, err
}

func (c *Dynamic) LivewireViewData(context.Context) (any, error) {
	return map[string]any{"total": c.state.Total}, nil
}

func (c *Dynamic) Render(ctx context.Context) (template.HTML, error) {
	return livewire.RenderTemplate(ctx, `<p>Total {{.total}}</p>`, map[string]any{"total": c.state.Total})
}

// Navigator redirects every way a component can, and reports what it knows
// about itself.
type Navigator struct {
	livewire.Component
	Info string `json:"info"`
	Code string `json:"code"`
}

func (c *Navigator) Template() string { return `<div>{{.Info}}</div>` }

func (c *Navigator) describe() string {
	return fmt.Sprintf("%s|%t|%t|%t", c.Name(), c.ID() != "", c.IsMounting(), c.Request() != nil)
}

func (c *Navigator) Mount(context.Context, livewire.Params) error {
	c.Info = c.describe()

	return nil
}

func (c *Navigator) Describe() { c.Info = c.describe() }

func (c *Navigator) Navigate() { c.RedirectNavigate("/dashboard") }

func (c *Navigator) ToRoute() error { return c.RedirectRoute("posts.show", "hello") }

func (c *Navigator) ToMissingRoute() error { return c.RedirectRoute("missing") }

func (c *Navigator) Intended() { c.RedirectIntended("/fallback") }

func (c *Navigator) FillErrorBag() {
	c.SetErrors(validation.Errors{{Field: "info", Messages: []string{"Info is wrong."}}, {Field: "code", Messages: []string{"Code is wrong."}}, {Field: "other", Messages: []string{"Not a property."}}})
	c.Info = fmt.Sprintf("%t %t %t %q", c.HasError(), c.HasError("info"), c.HasError("missing"), c.FirstError("code"))
	c.ResetValidation("info")
	c.Info += fmt.Sprintf(" %d", len(c.Errors()))
}

func (c *Navigator) ClearErrors() { c.ResetValidation() }
