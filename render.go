package livewire

import (
	"bytes"
	"context"
	"embed"
	"errors"
	"fmt"
	"hash/crc32"
	"html"
	"html/template"
	"io/fs"
	"maps"
	"regexp"
	"slices"
	"strings"
	"sync"

	"go.laravel.com/validation"
	"go.laravel.com/view"
	"go.laravel.com/web"
)

//go:embed views
var viewFiles embed.FS

func packageViews() fs.FS {
	files, err := fs.Sub(viewFiles, "views")
	if err != nil {
		panic(err)
	}

	return files
}

var (
	rootPattern = regexp.MustCompile(`(?:\n\s*|^\s*)<([a-zA-Z0-9\-]+)`)
	tagPattern  = regexp.MustCompile(`^[a-zA-Z][a-zA-Z0-9\-]*$`)
	idPattern   = regexp.MustCompile(`^[a-zA-Z0-9\-]+$`)
)

// renderState is what template helpers know about the component rendering.
type renderState struct {
	component *Component
	request   *web.Request
}

type renderKey struct{}

type requestKey struct{}

func renderStateFrom(ctx context.Context) *renderState {
	st, _ := ctx.Value(renderKey{}).(*renderState)

	return st
}

// requestFrom returns the request a view renders for, which the
// [ShareRequest] middleware or a component render put in ctx.
func requestFrom(ctx context.Context) *web.Request {
	if st := renderStateFrom(ctx); st != nil {
		return st.request
	}
	r, _ := ctx.Value(requestKey{}).(*web.Request)

	return r
}

// ShareRequest is the web middleware that lets views rendered for a request
// mount components with {{livewire "name"}}. The package adds it to the web
// group.
type ShareRequest struct{}

// Handle passes the request on with itself in its context.
func (ShareRequest) Handle(r *web.Request, next web.Next) *web.Response {
	return next(r.WithContext(context.WithValue(r.Context(), requestKey{}, r)))
}

// render renders w's HTML and marks its root element with the component's
// ID and name, as HandleComponents::render does. A component that skips its
// render returns fallback, or "" to leave the browser's HTML as it is.
func (lw *Livewire) render(r *web.Request, w Wired, fallback string) (string, error) {
	c := w.livewireComponent()
	if c.skipRender {
		out := c.skipRenderHTML
		if out == "" {
			out = fallback
		}
		if out == "" {
			return "", nil
		}

		return insertAttributes(out, [2]string{"wire:id", c.id}, [2]string{"wire:name", c.name})
	}

	if h, ok := w.(RenderingHook); ok {
		if err := lw.guard(r, w, h.Rendering(r)); err != nil {
			return "", err
		}
	}

	c.children = map[string]child{}
	c.keyCounters = map[string]int{}
	out, err := lw.renderHTML(r, w)
	if err != nil {
		return "", fmt.Errorf("livewire: rendering %s: %w", c.name, err)
	}
	out, err = insertAttributes(out, [2]string{"wire:id", c.id}, [2]string{"wire:name", c.name})
	if err != nil {
		return "", fmt.Errorf("livewire: rendering %s: %w", c.name, err)
	}

	if h, ok := w.(RenderedHook); ok {
		if err := lw.guard(r, w, h.Rendered(r, out)); err != nil {
			return "", err
		}
	}

	return out, nil
}

// renderHTML renders the component with its Render method, its Template, its
// View, or the view named after it.
func (lw *Livewire) renderHTML(r *web.Request, w Wired) (string, error) {
	c := w.livewireComponent()
	ctx := r.WithContext(context.WithValue(r.Context(), renderKey{}, &renderState{component: c, request: r}))

	var data any = w
	if p, ok := w.(ViewDataProvider); ok {
		d, err := p.LivewireViewData(ctx)
		if err != nil {
			return "", err
		}
		data = d
	}

	switch v := w.(type) {
	case Renderer:
		out, err := v.Render(ctx)

		return string(out), err
	case Templater:
		return lw.renderInline(ctx, v.Template(), data)
	case Viewer:
		out, err := view.Render(ctx, v.View(), data)

		return string(out), err
	}
	out, err := view.Render(ctx, lw.viewName(c.name), data)

	return string(out), err
}

// viewName returns the view of a component that names none.
func (lw *Livewire) viewName(name string) string {
	if lw.config.ViewPrefix == "" {
		return name
	}

	return lw.config.ViewPrefix + "." + name
}

// inlineTemplate is the data of the livewire::inline view, which renders an
// inline template with the request's helpers.
type inlineTemplate struct {
	Source string
	Data   any
}

// renderInline renders an html/template source with data, with Laravel's
// view helpers and Livewire's.
func (lw *Livewire) renderInline(ctx *web.Request, source string, data any) (string, error) {
	out, err := view.Render(ctx, "livewire::inline", inlineTemplate{Source: source, Data: data})

	return string(out), err
}

// templates caches parsed inline templates by their source.
type templates struct {
	parsed sync.Map // string -> *template.Template
}

func (lw *Livewire) inlineTemplateFor(source string) (*template.Template, error) {
	if t, ok := lw.inline.parsed.Load(source); ok {
		return t.(*template.Template), nil
	}
	names := view.Funcs(context.Background())
	maps.Copy(names, lw.viewFuncs(context.Background()))
	t, err := template.New("inline").Funcs(names).Parse(source)
	if err != nil {
		return nil, err
	}
	lw.inline.parsed.Store(source, t)

	return t, nil
}

// viewFuncs are the template helpers the package adds to every view.
func (lw *Livewire) viewFuncs(ctx context.Context) template.FuncMap {
	builtin := view.Funcs(ctx)
	builtinError, _ := builtin["error"].(func(string, ...string) string)
	builtinErrors, _ := builtin["errors"].(func(...string) validation.Errors)
	csrfToken, _ := builtin["csrfToken"].(func() string)

	return template.FuncMap{
		"livewire": func(name string, args ...any) (template.HTML, error) {
			return lw.mountFromView(ctx, name, args)
		},
		"livewireStyles": func() template.HTML {
			return template.HTML(lw.Styles())
		},
		"livewireScripts": func() template.HTML {
			token := ""
			if csrfToken != nil && requestFrom(ctx) != nil {
				token = csrfToken()
			}

			return template.HTML(lw.Scripts(token))
		},
		"livewireScriptConfig": func() template.HTML {
			token := ""
			if csrfToken != nil && requestFrom(ctx) != nil {
				token = csrfToken()
			}

			return template.HTML(lw.ScriptConfig(token))
		},
		"entangle": func(property string, live ...bool) (string, error) {
			st := renderStateFrom(ctx)
			if st == nil {
				return "", errors.New("livewire: entangle works only inside a component's view")
			}
			out := fmt.Sprintf("window.Livewire.find('%s').entangle('%s')", st.component.id, template.JSEscapeString(property))
			if len(live) > 0 && live[0] {
				out += ".live"
			}

			return out, nil
		},
		"error": func(field string, bag ...string) string {
			if st := renderStateFrom(ctx); st != nil {
				return st.component.FirstError(field)
			}
			if builtinError == nil {
				return ""
			}

			return builtinError(field, bag...)
		},
		"errors": func(bag ...string) validation.Errors {
			if st := renderStateFrom(ctx); st != nil {
				return st.component.errors
			}
			if builtinErrors == nil {
				return nil
			}

			return builtinErrors(bag...)
		},
		"livewireInline": func(in inlineTemplate) (template.HTML, error) {
			master, err := lw.inlineTemplateFor(in.Source)
			if err != nil {
				return "", err
			}
			t, err := master.Clone()
			if err != nil {
				return "", err
			}
			t.Funcs(builtin).Funcs(lw.viewFuncs(ctx))
			var out bytes.Buffer
			if err := t.Execute(&out, in.Data); err != nil {
				return "", err
			}

			return template.HTML(out.String()), nil
		},
	}
}

// mountFromView mounts a child component from a view, as @livewire() and
// <livewire:name /> do. Args are pairs of parameter names and values; "key"
// sets the child's wire:key and "lazy" makes it lazy.
func (lw *Livewire) mountFromView(ctx context.Context, name string, args []any) (template.HTML, error) {
	r := requestFrom(ctx)
	if r == nil {
		return "", errors.New("livewire: mounting a component needs the request: render the view for a request in the web group")
	}
	params := Params{}
	key := ""
	if len(args) == 1 {
		switch p := args[0].(type) {
		case Params:
			maps.Copy(params, p)
			args = nil
		case map[string]any:
			maps.Copy(params, p)
			args = nil
		}
	}
	if len(args)%2 != 0 {
		return "", fmt.Errorf("livewire: the parameters of %q must come in name and value pairs", name)
	}
	for i := 0; i < len(args); i += 2 {
		k, ok := args[i].(string)
		if !ok {
			return "", fmt.Errorf("livewire: parameter names of %q must be strings", name)
		}
		params[k] = args[i+1]
	}
	if k, ok := params["key"]; ok {
		key = fmt.Sprint(k)
		delete(params, "key")
	}

	var parent *Component
	if st := renderStateFrom(ctx); st != nil {
		parent = st.component
	}
	if parent != nil {
		if key == "" {
			// Children are counted by name, so one that appears or goes away
			// doesn't hand its key to a child of another component.
			key = fmt.Sprintf("lw-%08x-%d", crc32.ChecksumIEEE([]byte(parent.name+"/"+name)), parent.keyCounters[name])
			parent.keyCounters[name]++
		}
		if prev, ok := parent.previousChildren[key]; ok {
			// The browser already has this child: leave a stub in its
			// place, and the child keeps its own state.
			parent.children[key] = prev

			return template.HTML(fmt.Sprintf(`<%s wire:id="%s" wire:name="%s" wire:key="%s"></%s>`,
				prev.Tag, prev.ID, html.EscapeString(name), html.EscapeString(key), prev.Tag)), nil
		}
	}

	m, err := lw.mount(r, name, params, key, parent)
	if err != nil {
		return "", err
	}
	if parent != nil {
		parent.children[key] = child{Tag: firstTag(m.HTML), ID: m.Component.livewireComponent().id}
	}

	return template.HTML(m.HTML), nil
}

// insertAttributes adds attributes to the root element of markup, as
// Utils::insertAttributesIntoHtmlRoot does.
func insertAttributes(markup string, attrs ...[2]string) (string, error) {
	loc := rootPattern.FindStringSubmatchIndex(markup)
	if loc == nil {
		return "", ErrRootTagMissing
	}
	var b strings.Builder
	for _, a := range attrs {
		b.WriteString(" " + a[0] + `="` + html.EscapeString(a[1]) + `"`)
	}
	at := loc[3]

	return markup[:at] + b.String() + markup[at:], nil
}

// ErrRootTagMissing is a component view without a root element.
var ErrRootTagMissing = errors.New("livewire: encountered a component without a root tag; wrap the view in a single root element, such as <div>")

// firstTag returns the name of markup's first element.
func firstTag(markup string) string {
	if m := regexp.MustCompile(`<([a-zA-Z0-9\-]*)`).FindStringSubmatch(markup); m != nil && m[1] != "" {
		return m[1]
	}

	return "div"
}

func sortedKeys[V any](m map[string]V) []string {
	return slices.Sorted(maps.Keys(m))
}
