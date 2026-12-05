package livewire

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"html/template"
	"reflect"

	"go.laravel.com/web"
)

// RenderTemplate renders an inline html/template source with data, with
// Laravel's view helpers and Livewire's, as a component's Template is
// rendered. Call it from a [Renderer] with the ctx Render received.
func RenderTemplate(ctx context.Context, source string, data any) (template.HTML, error) {
	r, ok := ctx.(*web.Request)
	if !ok {
		return "", errors.New("livewire: RenderTemplate needs the request a component renders for")
	}
	out, err := From(r).renderInline(r, source, data)

	return template.HTML(out), err
}

// ViewFor returns the view a component named name renders when it names
// none, such as livewire.posts.create.
func (lw *Livewire) ViewFor(name string) string {
	return lw.viewName(name)
}

// CallFunc calls fn as Livewire calls an action: a first context.Context
// parameter receives ctx, the next parameters receive leading in order, and
// the rest receive params, JSON values the browser sent, converted to their
// types. fn may return nothing, a value, an error, or a value and an error.
// Components that dispatch actions to functions, such as Volt's, use it.
func CallFunc(ctx context.Context, fn any, leading []any, params []json.RawMessage) (any, error) {
	v := reflect.ValueOf(fn)
	if v.Kind() != reflect.Func {
		return nil, fmt.Errorf("livewire: CallFunc needs a function, not %T", fn)
	}
	var lw *Livewire
	if r, ok := ctx.(*web.Request); ok {
		lw = From(r)
	}
	values := make([]any, 0, len(leading)+len(params))
	values = append(values, leading...)
	for _, raw := range params {
		decoded, err := decodeJSON(raw)
		if err != nil {
			return nil, err
		}
		values = append(values, decoded)
	}

	return lw.invokeValues(ctx, v, values, false)
}
