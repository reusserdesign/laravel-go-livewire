package livewire

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"reflect"
	"strings"

	"go.laravel.com/validation"
	"go.laravel.com/web"
)

// newComponent builds a fresh instance of the component registered as name.
func (lw *Livewire) newComponent(r *web.Request, name, id string) (Wired, *Component, error) {
	def, err := lw.definition(name)
	if err != nil {
		return nil, nil, err
	}
	w := def.New()
	if w == nil {
		return nil, nil, fmt.Errorf("livewire: the constructor of %q returned nil", name)
	}
	c := w.livewireComponent()
	c.id = id
	c.name = name
	c.lw = lw
	c.self = w
	c.req = r
	c.children = map[string]child{}

	return w, c, nil
}

// mounted is a component's first render.
type mounted struct {
	HTML      string
	Component Wired
	Snapshot  *snapshot
	Effects   map[string]any
}

// Mount renders the component registered as name for the first time, with
// params, as Livewire::mount() does. It returns the component's HTML with its
// snapshot embedded, ready to place in a page.
func (lw *Livewire) Mount(r *web.Request, name string, params Params) (string, error) {
	m, err := lw.mount(r, name, params, "", nil)
	if err != nil {
		return "", err
	}

	return m.HTML, nil
}

func (lw *Livewire) mount(r *web.Request, name string, params Params, key string, parent *Component) (*mounted, error) {
	w, c, err := lw.newComponent(r, name, newID())
	if err != nil {
		return nil, err
	}
	c.mounting = true
	if parent != nil {
		c.parent = []string{parent.id, key}
	}
	params = maps.Clone(params)
	if params == nil {
		params = Params{}
	}

	lazy, deferred := lw.wantsLazy(w, params)
	var html string
	if lazy {
		c.lazyMounting = true
		c.lazyIsolated = true
		html, err = lw.placeholder(r, w, params, deferred)
		if err != nil {
			return nil, err
		}
	} else {
		if err := lw.runMount(r, w, params); err != nil {
			return nil, err
		}
		html, err = lw.render(r, w, "<div></div>")
		if err != nil {
			return nil, err
		}
		if err := lw.runDehydrate(r, w); err != nil {
			return nil, err
		}
	}

	snap, effects, err := lw.snapshot(w)
	if err != nil {
		return nil, err
	}
	encoded, err := snap.encode()
	if err != nil {
		return nil, err
	}
	effectsJSON, err := json.Marshal(effects)
	if err != nil {
		return nil, err
	}
	attrs := [][2]string{{"wire:snapshot", encoded}, {"wire:effects", string(effectsJSON)}}
	if key != "" {
		attrs = append(attrs, [2]string{"wire:key", key})
	}
	html, err = insertAttributes(html, attrs...)
	if err != nil {
		return nil, err
	}

	return &mounted{HTML: html, Component: w, Snapshot: snap, Effects: effects}, nil
}

// runMount assigns matching params to properties and runs Boot, Mount, and
// Booted.
func (lw *Livewire) runMount(r *web.Request, w Wired, params Params) error {
	state, err := stateValue(w)
	if err != nil {
		return err
	}
	for _, p := range propsOf(state.Type()) {
		value, ok := params[p.Name]
		if !ok {
			continue
		}
		if err := assignValue(lw, state.FieldByIndex(p.Index), value); err != nil {
			return fmt.Errorf("livewire: mounting %s with %s: %w", w.livewireComponent().name, p.Name, err)
		}
	}
	if h, ok := w.(Booter); ok {
		if err := lw.guard(r, w, h.Boot(r)); err != nil {
			return err
		}
	}
	if h, ok := w.(Mounter); ok {
		if err := lw.guard(r, w, h.Mount(r, params)); err != nil {
			return err
		}
	}
	if h, ok := w.(BootedHook); ok {
		if err := lw.guard(r, w, h.Booted(r)); err != nil {
			return err
		}
	}

	return nil
}

// assignValue sets target to a Go value, converting it when its type
// differs, as mount parameters arrive from views, routes, and tests.
func assignValue(lw *Livewire, target reflect.Value, value any) error {
	if value == nil {
		target.Set(reflect.Zero(target.Type()))

		return nil
	}
	v := reflect.ValueOf(value)
	if v.Type().AssignableTo(target.Type()) {
		target.Set(v)

		return nil
	}
	if v.Type().ConvertibleTo(target.Type()) && v.Kind() != reflect.String && target.Kind() != reflect.String {
		target.Set(v.Convert(target.Type()))

		return nil
	}
	data, err := lw.dehydrate(v)
	if err != nil {
		return err
	}

	return lw.hydrate(target, data)
}

func (lw *Livewire) runDehydrate(ctx context.Context, w Wired) error {
	if h, ok := w.(Dehydrater); ok {
		if err := lw.guard(ctx, w, h.Dehydrate(ctx)); err != nil {
			return err
		}
	}
	state, err := stateValue(w)
	if err != nil {
		return err
	}
	for _, p := range propsOf(state.Type()) {
		if err := lw.guard(ctx, w, callNamed(lw, ctx, w, "Dehydrate"+p.Field, state.FieldByIndex(p.Index).Interface())); err != nil {
			return err
		}
	}

	return nil
}

// snapshot dehydrates w's properties and collects its memo and effects.
func (lw *Livewire) snapshot(w Wired) (*snapshot, map[string]any, error) {
	c := w.livewireComponent()
	state, err := stateValue(w)
	if err != nil {
		return nil, nil, err
	}
	data := map[string]any{}
	for _, p := range propsOf(state.Type()) {
		value, err := lw.dehydrate(state.FieldByIndex(p.Index))
		if err != nil {
			return nil, nil, fmt.Errorf("livewire: dehydrating %s.%s: %w", c.name, p.Name, err)
		}
		data[p.Name] = value
	}

	children := map[string]any{}
	kept := c.children
	if c.skipRender && !c.mounting {
		// The browser keeps the children it has, so the memo keeps them too.
		kept = map[string]child{}
		for k, v := range c.previousChildren {
			kept[k] = v
		}
		for k, v := range c.children {
			kept[k] = v
		}
	}
	for k, v := range kept {
		children[k] = []any{v.Tag, v.ID}
	}

	errorsMemo := map[string]any{}
	for _, e := range c.errors {
		first, _, _ := strings.Cut(e.Field, ".")
		if _, ok := findProp(state.Type(), first); !ok {
			continue
		}
		messages := make([]any, len(e.Messages))
		for i, m := range e.Messages {
			messages[i] = m
		}
		errorsMemo[e.Field] = messages
	}

	memo := map[string]any{
		"id":       c.id,
		"name":     c.name,
		"path":     "",
		"method":   "GET",
		"release":  lw.config.ReleaseToken,
		"children": children,
		"scripts":  []any{},
		"assets":   []any{},
		"errors":   errorsMemo,
		"locale":   "en",
	}
	if c.req != nil && c.mounting {
		memo["path"] = strings.TrimPrefix(c.req.URL.Path, "/")
		memo["method"] = c.req.Method
	}
	if c.parent != nil {
		memo["parent"] = []any{c.parent[0], c.parent[1]}
	}
	switch {
	case c.lazyMounting:
		memo["lazyLoaded"] = false
		memo["lazyIsolated"] = c.lazyIsolated
	case c.lazyHydrating, c.lazyLoaded:
		memo["lazyLoaded"] = true
	}

	effects := map[string]any{}
	if (c.mounting && !c.lazyMounting) || c.lazyHydrating {
		if names := listenerNames(w); len(names) > 0 {
			effects["listeners"] = names
		}
	}
	if len(c.dispatches) > 0 {
		dispatches := make([]any, len(c.dispatches))
		for i, e := range c.dispatches {
			dispatches[i] = e.serialize()
		}
		effects["dispatches"] = dispatches
	}
	if len(c.js) > 0 {
		effects["xjs"] = c.js
	}
	if c.redirect != "" {
		effects["redirect"] = c.redirect
		if c.redirectNavigate {
			effects["redirectUsingNavigate"] = true
		}
	}

	snap, err := lw.sign(data, memo)
	if err != nil {
		return nil, nil, err
	}

	return snap, effects, nil
}

// componentPayload is one component's part of an update request.
type componentPayload struct {
	Snapshot string          `json:"snapshot"`
	Updates  json.RawMessage `json:"updates"`
	Calls    []callPayload   `json:"calls"`
}

type callPayload struct {
	Method   string            `json:"method"`
	Params   []json.RawMessage `json:"params"`
	Metadata map[string]any    `json:"metadata"`
}

// componentResponse is one component's part of an update response.
type componentResponse struct {
	Snapshot string         `json:"snapshot"`
	Effects  map[string]any `json:"effects"`
}

// update hydrates a component from its snapshot, applies the browser's
// updates and calls, renders it, and dehydrates it again, as
// HandleComponents::update does.
func (lw *Livewire) update(r *web.Request, payload componentPayload) (*componentResponse, Wired, error) {
	snap, err := lw.parseSnapshot(payload.Snapshot)
	if err != nil {
		return nil, nil, err
	}
	w, c, err := lw.newComponent(r, snap.Memo["name"].(string), snap.Memo["id"].(string))
	if err != nil {
		return nil, nil, err
	}
	if err := lw.restore(w, c, snap); err != nil {
		return nil, nil, err
	}
	bindUploads(r, w)

	if !c.lazyHydrating {
		if err := lw.runHydrate(r, w); err != nil {
			return nil, nil, err
		}
	}

	updates, err := orderedObject(payload.Updates)
	if err != nil {
		return nil, nil, ErrCorruptPayload
	}
	if err := lw.applyUpdates(r, w, updates); err != nil {
		return nil, nil, err
	}

	returns, err := lw.callMethods(r, w, payload.Calls)
	if err != nil {
		return nil, nil, err
	}

	bindUploads(r, w)
	effects := map[string]any{}
	html, err := lw.render(r, w, "")
	if err != nil {
		return nil, nil, err
	}
	if err := lw.runDehydrate(r, w); err != nil {
		return nil, nil, err
	}
	snapAfter, more, err := lw.snapshot(w)
	if err != nil {
		return nil, nil, err
	}
	for k, v := range more {
		effects[k] = v
	}
	if html != "" {
		effects["html"] = html
	}
	effects["returns"] = returns
	encoded, err := snapAfter.encode()
	if err != nil {
		return nil, nil, err
	}

	return &componentResponse{Snapshot: encoded, Effects: effects}, w, nil
}

// restore sets a component's properties and state from a verified snapshot.
func (lw *Livewire) restore(w Wired, c *Component, snap *snapshot) error {
	state, err := stateValue(w)
	if err != nil {
		return err
	}
	for _, p := range propsOf(state.Type()) {
		data, ok := snap.Data[p.Name]
		if !ok {
			continue
		}
		if err := lw.hydrate(state.FieldByIndex(p.Index), data); err != nil {
			return fmt.Errorf("livewire: hydrating %s.%s: %w", c.name, p.Name, err)
		}
	}

	if errs, ok := snap.Memo["errors"].(map[string]any); ok {
		for _, field := range sortedKeys(errs) {
			list, _ := errs[field].([]any)
			for _, m := range list {
				if message, ok := m.(string); ok {
					c.errors.Add(field, message)
				}
			}
		}
	}
	c.previousChildren = map[string]child{}
	if children, ok := snap.Memo["children"].(map[string]any); ok {
		for key, v := range children {
			pair, ok := v.([]any)
			if !ok || len(pair) != 2 {
				continue
			}
			tag, _ := pair[0].(string)
			id, _ := pair[1].(string)
			if !tagPattern.MatchString(tag) || !idPattern.MatchString(id) {
				return errors.New("livewire: invalid child component in the snapshot")
			}
			c.previousChildren[key] = child{Tag: tag, ID: id}
		}
	}
	if parent, ok := snap.Memo["parent"].([]any); ok && len(parent) == 2 {
		id, _ := parent[0].(string)
		key, _ := parent[1].(string)
		c.parent = []string{id, key}
	}
	if loaded, ok := snap.Memo["lazyLoaded"].(bool); ok {
		if loaded {
			c.lazyLoaded = true
		} else {
			c.lazyHydrating = true
		}
	}

	return nil
}

func (lw *Livewire) runHydrate(r *web.Request, w Wired) error {
	if h, ok := w.(Booter); ok {
		if err := lw.guard(r, w, h.Boot(r)); err != nil {
			return err
		}
	}
	if h, ok := w.(Hydrater); ok {
		if err := lw.guard(r, w, h.Hydrate(r)); err != nil {
			return err
		}
	}
	state, err := stateValue(w)
	if err != nil {
		return err
	}
	for _, p := range propsOf(state.Type()) {
		if err := lw.guard(r, w, callNamed(lw, r, w, "Hydrate"+p.Field, state.FieldByIndex(p.Index).Interface())); err != nil {
			return err
		}
	}
	if h, ok := w.(BootedHook); ok {
		if err := lw.guard(r, w, h.Booted(r)); err != nil {
			return err
		}
	}

	return nil
}

// update is one property the browser changed.
type propertyUpdate struct {
	Path  string
	Value any
}

// applyUpdates sets the properties the browser changed, running the
// Updating hooks before each and the Updated hooks after all of them.
func (lw *Livewire) applyUpdates(r *web.Request, w Wired, updates []propertyUpdate) error {
	c := w.livewireComponent()
	state, err := stateValue(w)
	if err != nil {
		return err
	}
	var finishes []func() error
	for _, u := range updates {
		segs := splitPath(u.Path)
		if max := lw.config.Payload.MaxNestingDepth; max > 0 && len(segs) > max {
			return &PayloadError{Limit: "property nesting depth", Actual: len(segs), Max: max}
		}
		p, ok := findProp(state.Type(), segs[0])
		if !ok {
			return &PropertyNotFoundError{Property: segs[0], Component: c.name}
		}
		if p.Locked {
			return &LockedPropertyError{Property: segs[0]}
		}
		finish, err := lw.updateProperty(r, w, state, p, segs, u.Value)
		if err != nil {
			return err
		}
		finishes = append(finishes, finish)
	}
	for _, finish := range finishes {
		if err := finish(); err != nil {
			return err
		}
	}

	return nil
}

// updateProperty sets one property path and returns a function that runs its
// Updated hooks.
func (lw *Livewire) updateProperty(ctx context.Context, w Wired, state reflect.Value, p prop, segs []string, value any) (func() error, error) {
	path := strings.Join(segs, ".")
	var afterFirst, afterLast string
	nested := ""
	if len(segs) > 1 {
		afterFirst = strings.Join(segs[1:], ".")
		afterLast = segs[len(segs)-1]
		nested = p.Field + studly(strings.Join(segs[1:], "_"))
	}

	if h, ok := w.(UpdatingHook); ok {
		if err := lw.guard(ctx, w, h.Updating(ctx, path, value)); err != nil {
			return nil, err
		}
	}
	if err := lw.guard(ctx, w, callNamed(lw, ctx, w, "Updating"+p.Field, value, afterFirst)); err != nil {
		return nil, err
	}
	if nested != "" {
		if err := lw.guard(ctx, w, callNamed(lw, ctx, w, "Updating"+nested, value, afterLast)); err != nil {
			return nil, err
		}
	}

	if err := lw.setPath(state, segs, value); err != nil {
		return nil, err
	}

	return func() error {
		current := value
		if v, ok := getPath(state, segs); ok {
			current = v.Interface()
		}
		if h, ok := w.(UpdatedHook); ok {
			if err := lw.guard(ctx, w, h.Updated(ctx, path, current)); err != nil {
				return err
			}
		}
		if err := lw.guard(ctx, w, callNamed(lw, ctx, w, "Updated"+p.Field, current, afterFirst)); err != nil {
			return err
		}
		if nested != "" {
			return lw.guard(ctx, w, callNamed(lw, ctx, w, "Updated"+nested, current, afterLast))
		}

		return nil
	}, nil
}

// guard passes an error from a hook or an action through the component's
// error handling: validation failures become the component's errors, and an
// ExceptionHook may handle the rest. It returns the error that should fail
// the request, or nil.
func (lw *Livewire) guard(ctx context.Context, w Wired, err error) error {
	if err == nil {
		return nil
	}
	c := w.livewireComponent()
	if invalid, ok := errors.AsType[*ValidationError](err); ok {
		c.errors = invalid.Errors

		return nil
	}
	if invalid, ok := errors.AsType[*web.InputError](err); ok {
		c.errors = append(validation.Errors(nil), invalid.Fields...)

		return nil
	}
	if h, ok := w.(ExceptionHook); ok {
		return h.Exception(ctx, err)
	}

	return err
}

// orderedObject decodes a JSON object into its members in order.
func orderedObject(raw json.RawMessage) ([]propertyUpdate, error) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || string(trimmed) == "null" || string(trimmed) == "[]" {
		return nil, nil
	}
	dec := json.NewDecoder(bytes.NewReader(trimmed))
	dec.UseNumber()
	tok, err := dec.Token()
	if err != nil {
		return nil, err
	}
	if delim, ok := tok.(json.Delim); !ok || delim != '{' {
		return nil, errors.New("livewire: updates must be an object")
	}
	var updates []propertyUpdate
	for dec.More() {
		tok, err := dec.Token()
		if err != nil {
			return nil, err
		}
		key, ok := tok.(string)
		if !ok || key == "" {
			return nil, errors.New("livewire: invalid update key")
		}
		var value any
		if err := dec.Decode(&value); err != nil {
			return nil, err
		}
		updates = append(updates, propertyUpdate{Path: key, Value: value})
	}

	return updates, nil
}

// studly converts snake_case to StudlyCase, as Str::studly.
func studly(s string) string {
	var b strings.Builder
	for _, part := range strings.FieldsFunc(s, func(r rune) bool { return r == '_' || r == '-' || r == '.' }) {
		b.WriteString(strings.ToUpper(part[:1]) + part[1:])
	}

	return b.String()
}
