package livewire

import (
	"context"
	"encoding/json/jsontext"
	"errors"
	"fmt"
	"slices"
	"strings"

	"go.laravel.com/urls"
	"go.laravel.com/validation"
	"go.laravel.com/web"
)

// Component is the base every component embeds. It holds the component's
// identity and the effects its actions queue for the browser, such as
// dispatched events, redirects, and validation errors.
//
// Its methods are never callable from the browser.
type Component struct {
	id   string
	name string

	lw     *Livewire
	self   Wired
	req    *web.Request
	errors validation.Errors

	dispatches       []*Event
	js               []jsCall
	redirect         string
	redirectNavigate bool
	skipRender       bool
	skipRenderHTML   string
	mounting         bool
	memoized         map[string]any

	children         map[string]child
	previousChildren map[string]child
	parent           []string
	keyCounters      map[string]int

	lazyMounting  bool
	lazyHydrating bool
	lazyLoaded    bool
	lazyIsolated  bool
}

type child struct {
	Tag string
	ID  string
}

type jsCall struct {
	Expression string `json:"expression"`
	Params     []any  `json:"params"`
}

func (c *Component) livewireComponent() *Component { return c }

// ID returns the component's ID, which the browser uses to address it.
func (c *Component) ID() string { return c.id }

// Name returns the name the component is registered under.
func (c *Component) Name() string { return c.name }

// Request returns the request the component is handling: the page request
// while it mounts, and the update request afterwards. It is nil outside a
// request, such as in a unit test that builds the struct directly.
func (c *Component) Request() *web.Request { return c.req }

// IsMounting reports whether the component is mounting, rather than handling
// an update from the browser.
func (c *Component) IsMounting() bool { return c.mounting }

// Dispatch dispatches a browser event that other components, and Alpine, may
// listen for, as $this->dispatch() does. Params are passed to listeners in
// order; pass a single [Params] to send them by name instead:
//
//	c.Dispatch("post-created", livewire.Params{"title": post.Title})
//
// Chain To, Self, or Ref on the returned event to choose who receives it.
func (c *Component) Dispatch(name string, params ...any) *Event {
	event := newEvent(name, params)
	c.dispatches = append(c.dispatches, event)

	return event
}

// Js evaluates a JavaScript expression in the browser after the update, as
// $this->js() does. $wire is in scope.
func (c *Component) Js(expression string, params ...any) {
	if params == nil {
		params = []any{}
	}
	c.js = append(c.js, jsCall{Expression: expression, Params: params})
}

// Redirect sends the browser to url once the update finishes. Unless
// LIVEWIRE_RENDER_ON_REDIRECT is on, the component doesn't render again.
func (c *Component) Redirect(url string) {
	c.redirect = url
	c.redirectNavigate = false
	if c.lw == nil || !c.lw.config.RenderOnRedirect {
		c.skipRender = true
	}
}

// RedirectNavigate redirects like [Component.Redirect], but with
// wire:navigate's SPA-style page visit, as redirect($url, navigate: true).
func (c *Component) RedirectNavigate(url string) {
	c.Redirect(url)
	c.redirectNavigate = true
}

// RedirectRoute redirects to a named route, as redirectRoute() does.
func (c *Component) RedirectRoute(name string, params ...any) error {
	if c.req == nil {
		return errors.New("livewire: RedirectRoute needs a request")
	}
	url, err := urls.Route(c.req, name, params...)
	if err != nil {
		return err
	}
	c.Redirect(url)

	return nil
}

// RedirectIntended redirects to the URL the session stored as intended,
// such as the page a guest tried to reach before logging in, or to
// fallback.
func (c *Component) RedirectIntended(fallback string) {
	url := fallback
	if c.req != nil && c.req.HasSession() {
		if intended, ok := c.req.Session().Pull[string]("url.intended"); ok && intended != "" {
			url = intended
		}
	}
	c.Redirect(url)
}

// SkipRender keeps the browser's HTML as it is after this update, as
// $this->skipRender() does. Properties still sync.
func (c *Component) SkipRender() {
	c.skipRender = true
}

// Errors returns the component's validation errors.
func (c *Component) Errors() validation.Errors {
	return c.errors
}

// HasError reports whether field has a validation error. With no field, it
// reports whether any field has one.
func (c *Component) HasError(field ...string) bool {
	if len(field) == 0 {
		return len(c.errors) > 0
	}

	return len(c.errors.Messages(field[0])) > 0
}

// FirstError returns field's first validation error, or "".
func (c *Component) FirstError(field string) string {
	if messages := c.errors.Messages(field); len(messages) > 0 {
		return messages[0]
	}

	return ""
}

// AddError adds a validation error to field, as addError() does.
func (c *Component) AddError(field, message string) {
	c.errors.Add(field, message)
}

// SetErrors replaces the component's validation errors.
func (c *Component) SetErrors(errs validation.Errors) {
	c.errors = slices.Clone(errs)
}

// ResetErrorBag clears the validation errors of fields, or of every field
// when none are given, as resetErrorBag() does.
func (c *Component) ResetErrorBag(fields ...string) {
	if len(fields) == 0 {
		c.errors = nil

		return
	}
	c.errors = slices.DeleteFunc(c.errors, func(e validation.FieldError) bool {
		return slices.Contains(fields, e.Field)
	})
}

// ResetValidation is [Component.ResetErrorBag], as resetValidation().
func (c *Component) ResetValidation(fields ...string) {
	c.ResetErrorBag(fields...)
}

// Validate checks the component's properties against its Rules method, as
// $this->validate() does. On failure it stores the errors on the component
// and returns a [*ValidationError]; return that error from an action and the
// component renders again with the errors:
//
//	func (c *CreatePost) Save(ctx context.Context) error {
//		if err := c.Validate(ctx); err != nil {
//			return err
//		}
//		// Store the post...
//	}
func (c *Component) Validate(ctx context.Context) error {
	failed, err := c.validate(ctx)
	if err != nil {
		return err
	}
	c.errors = failed
	if len(failed) > 0 {
		return &ValidationError{Errors: failed}
	}

	return nil
}

// ValidateOnly validates field alone, as validateOnly() does: it replaces
// field's errors and keeps every other field's.
func (c *Component) ValidateOnly(ctx context.Context, field string) error {
	failed, err := c.validate(ctx)
	if err != nil {
		return err
	}
	c.ResetErrorBag(field)
	var own validation.Errors
	for _, e := range failed {
		if e.Field == field || strings.HasPrefix(e.Field, field+".") {
			own = append(own, e)
			c.errors = append(c.errors, e)
		}
	}
	if len(own) > 0 {
		return &ValidationError{Errors: own}
	}

	return nil
}

func (c *Component) validate(ctx context.Context) (validation.Errors, error) {
	if c.self == nil {
		return nil, errors.New("livewire: Validate called on a component that Livewire didn't build")
	}
	var rules validation.Rules
	if r, ok := c.self.(RulesProvider); ok {
		rules = r.LivewireRules()
	}
	if ctx == nil {
		ctx = context.Background()
	}
	in, err := c.validationInput()
	if err != nil {
		return nil, err
	}

	return validation.Validator{Rules: rules}.Validate(ctx, in)
}

// validationInput returns the component's state as validation input: its
// properties as the browser sees them, as Laravel validates
// $this->all(), and its uploads as files.
func (c *Component) validationInput() (validation.Input, error) {
	state, err := stateValue(c.self)
	if err != nil {
		return validation.Input{}, err
	}
	data := map[string]any{}
	files := map[jsontext.Pointer][]validation.File{}
	for _, p := range propsOf(state.Type()) {
		field := state.FieldByIndex(p.Index)
		ptr := jsontext.Pointer("").AppendToken(p.Name)
		switch v := field.Interface().(type) {
		case *TemporaryUpload:
			if v != nil {
				files[ptr] = []validation.File{v}
			}

			continue
		case []*TemporaryUpload:
			for _, u := range v {
				if u != nil {
					files[ptr] = append(files[ptr], u)
				}
			}

			continue
		}
		value, err := c.lw.dehydrate(field)
		if err != nil {
			return validation.Input{}, err
		}
		data[p.Name] = stripTuples(value)
	}

	return validation.Input{Target: stateOf(c.self), Data: data, Files: files}, nil
}

// ValidationError is a failed [Component.Validate]. Returned from an action,
// it stops the remaining actions of the update, and the component renders
// with its errors.
type ValidationError struct {
	Errors validation.Errors
}

func (e *ValidationError) Error() string {
	var fields []string
	for _, f := range e.Errors {
		fields = append(fields, f.Field)
	}

	return fmt.Sprintf("livewire: validation failed for %s", strings.Join(fields, ", "))
}

// Memo returns the value compute returns for key, computing it once per
// request, as #[Computed] caches a computed property. Call it from a method
// that templates read:
//
//	func (c *ShowPosts) Posts() ([]models.Post, error) {
//		return livewire.Memo(&c.Component, "posts", func() ([]models.Post, error) {
//			return model.Query[models.Post]().Get(c.Request())
//		})
//	}
func Memo[T any](c *Component, key string, compute func() (T, error)) (T, error) {
	if v, ok := c.memoized[key]; ok {
		return v.(T), nil
	}
	v, err := compute()
	if err != nil {
		return v, err
	}
	if c.memoized == nil {
		c.memoized = map[string]any{}
	}
	c.memoized[key] = v

	return v, nil
}

// Forget clears a value [Memo] cached, as unset($this->posts) does.
func (c *Component) Forget(key string) {
	delete(c.memoized, key)
}

// Params are named parameters: mount parameters from a view, a route, or a
// test, and named event parameters for [Component.Dispatch].
type Params map[string]any

// Has reports whether the parameter key was given.
func (p Params) Has(key string) bool {
	_, ok := p[key]

	return ok
}

// String returns the parameter key as a string, or "".
func (p Params) String(key string) string {
	v, ok := p[key]
	if !ok || v == nil {
		return ""
	}

	return toString(v)
}

// Int returns the parameter key as an int, converting strings and floats,
// as route parameters and JSON numbers arrive; it returns 0 when key is
// missing or isn't a whole number.
func (p Params) Int(key string) int {
	v, ok := p[key]
	if !ok {
		return 0
	}
	if n, isInt := v.(int); isInt {
		return n
	}
	n, err := toInt(v, 64)
	if err != nil {
		return 0
	}

	return int(n)
}

// Bool returns the parameter key as a bool, converting "1", "true", and
// "on"; it returns false when key is missing.
func (p Params) Bool(key string) bool {
	b, _ := toBool(p[key])

	return b
}

// newID returns a random component ID, as str()->random(20).
func newID() string {
	return randomString(20)
}
