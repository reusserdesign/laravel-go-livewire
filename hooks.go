package livewire

import (
	"context"
	"encoding/json"
	"html/template"
	"strings"

	"go.laravel.com/validation"
)

// Lifecycle hooks. A component implements the ones it needs; Livewire calls
// them in the order Livewire's PHP lifecycle does. A hook that returns an
// error stops the request with it.
//
// Property-specific hooks follow Livewire's naming too, and are found by
// name: UpdatingTitle and UpdatedTitle run around an update of the Title
// field, with the new value as their argument (and an optional
// context.Context first), and HydrateTitle and DehydrateTitle run with the
// field's value.
type (
	// Booter is called at the start of every request, before Mount or
	// Hydrate.
	Booter interface {
		Boot(ctx context.Context) error
	}

	// BootedHook is called after Mount or Hydrate, on every request.
	BootedHook interface {
		Booted(ctx context.Context) error
	}

	// Mounter is called once, when the component first renders. Params are
	// the parameters it was mounted with; ones that match a property's
	// name are assigned to it before Mount runs.
	Mounter interface {
		Mount(ctx context.Context, params Params) error
	}

	// Hydrater is called on every update request, after the properties are
	// restored from the snapshot and before updates apply.
	Hydrater interface {
		Hydrate(ctx context.Context) error
	}

	// Dehydrater is called at the end of every request, before the
	// properties are stored in the snapshot.
	Dehydrater interface {
		Dehydrate(ctx context.Context) error
	}

	// UpdatingHook is called before the browser updates a property, with
	// its dotted path and new value.
	UpdatingHook interface {
		Updating(ctx context.Context, path string, value any) error
	}

	// UpdatedHook is called after the browser updates a property. Every
	// update of a request is applied before the first UpdatedHook runs.
	UpdatedHook interface {
		Updated(ctx context.Context, path string, value any) error
	}

	// RenderingHook is called before the component renders.
	RenderingHook interface {
		Rendering(ctx context.Context) error
	}

	// RenderedHook is called with the component's HTML after it renders.
	RenderedHook interface {
		Rendered(ctx context.Context, html string) error
	}

	// ExceptionHook sees errors from hooks and actions. Return nil to handle
	// the error and continue, as $stopPropagation() does, or an error to
	// fail the request.
	ExceptionHook interface {
		Exception(ctx context.Context, err error) error
	}
)

// Rendering. A component renders, in order of preference: its own Render
// method, its Template, its View, or the view named after it under
// LIVEWIRE_VIEW_PATH, such as livewire.posts.create for posts.create. Views
// and templates receive the component itself as their data, so they read
// properties as {{.Title}} and call methods, such as computed properties,
// as {{.Total}}.
type (
	// Renderer renders the component's HTML itself.
	Renderer interface {
		Render(ctx context.Context) (template.HTML, error)
	}

	// Templater returns an inline html/template source to render, as a
	// render() method that returns a Blade string.
	Templater interface {
		Template() string
	}

	// Viewer names the view to render, such as "livewire.counter".
	Viewer interface {
		View() string
	}
)

// Optional behavior.
type (
	// Listener maps browser events to the actions that handle them, as
	// $listeners and #[On] do:
	//
	//	func (c *Dashboard) Listeners() map[string]string {
	//		return map[string]string{"post-created": "Refresh"}
	//	}
	Listener interface {
		Listeners() map[string]string
	}

	// LazyLoader marks a component as lazy, as #[Lazy] does: it renders a
	// placeholder first and mounts when it scrolls into view. Mount it with
	// "lazy" false to load it right away.
	LazyLoader interface {
		Lazy() bool
	}

	// Placeholderer renders a lazy component's placeholder, which must have
	// a single root element.
	Placeholderer interface {
		Placeholder(ctx context.Context) (template.HTML, error)
	}

	// Layouter names the layout view a full-page component renders inside,
	// as #[Layout].
	Layouter interface {
		Layout() string
	}

	// Titler gives a full-page component's title, as #[Title].
	Titler interface {
		Title() string
	}
)

// Extension points for components that keep their state somewhere other than
// their own fields, such as Volt's functional components. Ordinary
// components never need them.
type (
	// StateHolder returns a pointer to the struct whose exported fields are
	// the component's properties, in place of the component itself.
	StateHolder interface {
		LivewireState() any
	}

	// MethodCaller handles actions the component's own methods don't. It
	// returns whether it found the action.
	MethodCaller interface {
		LivewireCall(ctx context.Context, method string, params []json.RawMessage) (result any, found bool, err error)
	}

	// ViewDataProvider returns the data the component's view renders with,
	// in place of the component itself.
	ViewDataProvider interface {
		LivewireViewData(ctx context.Context) (any, error)
	}

	// RulesProvider returns validation rules for the component's state,
	// when the state's own Rules method can't provide them.
	RulesProvider interface {
		LivewireRules() validation.Rules
	}
)

// protectedMethod reports whether the browser may not call a method, as
// Livewire refuses to call lifecycle hooks and its own internals.
func protectedMethod(name string) bool {
	switch name {
	case "Mount", "Boot", "Booted", "Exception", "Rendering", "Rendered", "Render",
		"Template", "View", "Rules", "Messages", "Attributes", "Listeners", "Lazy",
		"Placeholder", "Layout", "Title", "Hydrate", "Dehydrate", "Updating", "Updated",
		"ID", "Name", "Request", "IsMounting", "Dispatch", "Js", "Redirect",
		"RedirectNavigate", "RedirectRoute", "RedirectIntended", "SkipRender",
		"Errors", "HasError", "FirstError", "AddError", "SetErrors", "ResetErrorBag",
		"ResetValidation", "Validate", "ValidateOnly", "Forget", "Reset", "Pull":
		return true
	}
	for _, prefix := range []string{"Hydrate", "Dehydrate", "Updating", "Updated", "Livewire"} {
		if strings.HasPrefix(name, prefix) {
			return true
		}
	}

	return false
}
