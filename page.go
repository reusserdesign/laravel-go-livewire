package livewire

import (
	"html/template"
	"regexp"

	"go.laravel.com/routing"
	"go.laravel.com/view"
	"go.laravel.com/web"
)

// PageLayout is the data a full-page component's layout view renders with.
// The layout outputs the component with {{.Slot}}, as a Blade layout outputs
// $slot:
//
//	<!-- resources/views/layouts/app.html -->
//	<html>
//	<head><title>{{.Title}}</title></head>
//	<body>{{.Slot}}</body>
//	</html>
type PageLayout struct {
	// Title is the component's Title, if it has one.
	Title string
	// Slot is the component's HTML.
	Slot template.HTML
	// Component is the component itself.
	Component Wired
}

// Page returns a handler that renders the component registered as name as a
// full page, inside its layout, as Route::livewire() does. The route's
// parameters are the component's mount parameters:
//
//	route.Get("/posts/{post}", livewire.Page("posts.show"))
func Page(name string) web.Handler {
	return func(r *web.Request) *web.Response {
		return From(r).page(r, name)
	}
}

// Route registers a full-page component at uri, as Route::livewire():
//
//	livewire.Route(route, "/counter", "counter").Name("counter")
func Route(route *routing.Router, uri, name string) *routing.Route {
	return route.Get(uri, Page(name))
}

var routeParam = regexp.MustCompile(`\{([A-Za-z_][A-Za-z0-9_]*)(?::[^}]*)?\??\}`)

func (lw *Livewire) page(r *web.Request, name string) *web.Response {
	params := Params{}
	for _, m := range routeParam.FindAllStringSubmatch(r.Route().URI, -1) {
		if value := r.PathValue(m[1]); value != "" {
			params[m[1]] = value
		}
	}

	m, err := lw.mount(r, name, params, "", nil)
	if err != nil {
		return web.Fail(err)
	}
	if c := m.Component.livewireComponent(); c.redirect != "" {
		return web.Redirect(c.redirect)
	}

	layout := lw.config.Layout
	if l, ok := m.Component.(Layouter); ok && l.Layout() != "" {
		layout = l.Layout()
	}
	if layout == "" || !view.Exists(r, layout) {
		layout = "livewire::layout"
	}
	data := PageLayout{Slot: template.HTML(m.HTML), Component: m.Component}
	if t, ok := m.Component.(Titler); ok {
		data.Title = t.Title()
	}
	html, err := view.Render(r, layout, data)
	if err != nil {
		return web.Fail(err)
	}

	return web.HTML(string(html))
}
