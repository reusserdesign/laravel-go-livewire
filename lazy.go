package livewire

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"html/template"
	"reflect"

	"go.laravel.com/view"
	"go.laravel.com/web"
)

// wantsLazy reports whether a mount should render a placeholder, from its
// "lazy" or "defer" parameter or the component's LazyLoader, and whether it
// loads as soon as the page does rather than when it scrolls into view. It
// removes those parameters.
func (lw *Livewire) wantsLazy(w Wired, params Params) (lazy, deferred bool) {
	explicit := false
	if v, ok := params["lazy"]; ok {
		explicit = true
		delete(params, "lazy")
		switch v := v.(type) {
		case bool:
			lazy = v
		case string:
			lazy = v != "" && v != "false"
			deferred = v == "on-load"
		}
	}
	if v, ok := params["defer"]; ok {
		delete(params, "defer")
		if b, isBool := v.(bool); !isBool || b {
			lazy, deferred, explicit = true, true, true
		}
	}
	if !explicit {
		if l, ok := w.(LazyLoader); ok && l.Lazy() {
			lazy = true
		}
	}

	return lazy, deferred
}

// lazyPayload carries a lazy component's mount parameters through the
// browser to the request that loads it, signed so the browser can't change
// them.
type lazyPayload struct {
	Component string `json:"component"`
	Params    any    `json:"params"`
	Checksum  string `json:"checksum"`
}

func (lw *Livewire) lazySum(component string, params any) (string, error) {
	raw, err := json.Marshal(map[string]any{"component": component, "params": params})
	if err != nil {
		return "", err
	}
	canonical, err := decodeJSON(raw)
	if err != nil {
		return "", err
	}
	if raw, err = json.Marshal(canonical); err != nil {
		return "", err
	}
	mac := hmac.New(sha256.New, lw.key)
	mac.Write([]byte("livewire-lazy:"))
	mac.Write(raw)

	return hex.EncodeToString(mac.Sum(nil)), nil
}

// placeholder renders a lazy component's placeholder, which loads the
// component with $wire.__lazyLoad when it scrolls into view, or right away
// when deferred.
func (lw *Livewire) placeholder(r *web.Request, w Wired, params Params, deferred bool) (string, error) {
	c := w.livewireComponent()
	dehydrated, err := lw.dehydrate(reflect.ValueOf(map[string]any(params)))
	if err != nil {
		return "", err
	}
	sum, err := lw.lazySum(c.name, dehydrated)
	if err != nil {
		return "", err
	}
	raw, err := json.Marshal(lazyPayload{Component: c.name, Params: dehydrated, Checksum: sum})
	if err != nil {
		return "", err
	}
	encoded := base64.StdEncoding.EncodeToString(raw)

	markup, err := lw.placeholderHTML(r, w)
	if err != nil {
		return "", err
	}
	attr := "x-intersect"
	if deferred {
		attr = "x-init"
	}
	c.skipRender = true

	return insertAttributes(markup,
		[2]string{attr, "$wire.__lazyLoad('" + encoded + "')"},
		[2]string{"wire:id", c.id},
		[2]string{"wire:name", c.name},
	)
}

func (lw *Livewire) placeholderHTML(r *web.Request, w Wired) (string, error) {
	ctx := r.WithContext(context.WithValue(r.Context(), renderKey{}, &renderState{component: w.livewireComponent(), request: r}))
	if p, ok := w.(Placeholderer); ok {
		out, err := p.Placeholder(ctx)

		return string(out), err
	}
	if lw.config.Placeholder != "" {
		out, err := view.Render(ctx, lw.config.Placeholder, w)

		return string(out), err
	}

	return string(template.HTML("<div></div>")), nil
}

// lazyLoad mounts a lazy component when the browser asks, as
// SupportLazyLoading handles __lazyLoad.
func (lw *Livewire) lazyLoad(r *web.Request, w Wired, params []json.RawMessage) error {
	c := w.livewireComponent()
	if c.lazyLoaded || !c.lazyHydrating {
		return nil
	}
	if len(params) < 1 {
		return ErrCorruptPayload
	}
	var encoded string
	if err := json.Unmarshal(params[0], &encoded); err != nil {
		return ErrCorruptPayload
	}
	raw, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil {
		return ErrCorruptPayload
	}
	decoded, err := decodeJSON(raw)
	if err != nil {
		return ErrCorruptPayload
	}
	root, ok := decoded.(map[string]any)
	if !ok {
		return ErrCorruptPayload
	}
	component, _ := root["component"].(string)
	sum, _ := root["checksum"].(string)
	expected, err := lw.lazySum(component, root["params"])
	if err != nil || component != c.name || !hmac.Equal([]byte(expected), []byte(sum)) {
		return ErrCorruptPayload
	}
	mountParams, _ := stripTuples(root["params"]).(map[string]any)

	return lw.runMount(r, w, Params(mountParams))
}
