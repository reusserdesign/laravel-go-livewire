package livewire

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"reflect"
	"slices"
	"strings"

	"go.laravel.com/web"
)

var (
	contextType = reflect.TypeFor[context.Context]()
	errorType   = reflect.TypeFor[error]()
)

// callMethods runs the actions the browser called, in order, and returns
// their return values, as HandleComponents::callMethods does.
func (lw *Livewire) callMethods(r *web.Request, w Wired, calls []callPayload) ([]any, error) {
	c := w.livewireComponent()
	if max := lw.config.Payload.MaxCalls; max > 0 && len(calls) > max {
		return nil, &PayloadError{Limit: "number of calls", Actual: len(calls), Max: max}
	}
	renderless := len(calls) > 0
	returns := make([]any, 0, len(calls))
	for _, call := range calls {
		if !isRenderless(call) {
			renderless = false
		}
		result, err := lw.call(r, w, call)
		if err = lw.guard(r, w, err); err != nil {
			return nil, err
		}
		if resp, ok := result.(*web.Response); ok {
			// A redirect response from an action redirects the browser,
			// and takes the response's place among the returns.
			// It is nil when the action failed or had nowhere to go.
			if resp != nil {
				if location := resp.Header.Get("Location"); location != "" {
					c.Redirect(location)
				}
			}
			result = nil
		}
		returns = append(returns, result)
	}
	if renderless {
		c.skipRender = true
	}

	return returns, nil
}

func isRenderless(call callPayload) bool {
	if flag, ok := call.Metadata["renderless"].(bool); ok && flag {
		return true
	}

	return call.Method == "_startUpload"
}

// call runs one action: a magic action, an event listener, a file upload
// step, or one of the component's own exported methods.
func (lw *Livewire) call(r *web.Request, w Wired, call callPayload) (any, error) {
	c := w.livewireComponent()
	switch call.Method {
	case "$refresh", "$commit", "$sync":
		return nil, nil
	case "$set":
		if len(call.Params) < 2 {
			return nil, fmt.Errorf("livewire: $set needs a property and a value")
		}
		var path string
		if err := json.Unmarshal(call.Params[0], &path); err != nil {
			return nil, err
		}
		value, err := decodeJSON(call.Params[1])
		if err != nil {
			return nil, err
		}

		return nil, lw.applyUpdates(r, w, []propertyUpdate{{Path: path, Value: value}})
	case "$toggle":
		if len(call.Params) < 1 {
			return nil, fmt.Errorf("livewire: $toggle needs a property")
		}
		var path string
		if err := json.Unmarshal(call.Params[0], &path); err != nil {
			return nil, err
		}
		state, err := stateValue(w)
		if err != nil {
			return nil, err
		}
		current, _ := getPath(state, splitPath(path))
		on := current.IsValid() && current.Kind() == reflect.Bool && current.Bool()

		return nil, lw.applyUpdates(r, w, []propertyUpdate{{Path: path, Value: !on}})
	case "__dispatch":
		return lw.dispatchToListener(r, w, call.Params)
	case "__lazyLoad":
		return nil, lw.lazyLoad(r, w, call.Params)
	case "_startUpload", "_finishUpload", "_uploadErrored", "_removeUpload":
		return lw.uploadAction(r, w, call.Method, call.Params)
	}

	if c.lazyHydrating {
		// A lazy component that hasn't loaded has no state to act on yet.
		return nil, nil
	}

	method, ok := actionMethod(w, call.Method)
	if !ok {
		if caller, isCaller := w.(MethodCaller); isCaller {
			result, found, err := caller.LivewireCall(r, call.Method, call.Params)
			if found {
				return result, err
			}
		}

		return nil, &MethodNotFoundError{Method: call.Method, Component: c.name}
	}

	return lw.invoke(r, method, call.Params)
}

// actionMethod finds the exported method the browser may call as name: the
// method itself, or with its first letter capitalized, so wire:click="save"
// calls Save. Lifecycle hooks and the methods of Component aren't actions.
func actionMethod(w Wired, name string) (reflect.Value, bool) {
	if name == "" || strings.ContainsAny(name, ".$ ") {
		return reflect.Value{}, false
	}
	goName := strings.ToUpper(name[:1]) + name[1:]
	if protectedMethod(goName) {
		return reflect.Value{}, false
	}
	t := reflect.TypeOf(w)
	m, ok := t.MethodByName(goName)
	if !ok {
		return reflect.Value{}, false
	}
	if _, promoted := reflect.PointerTo(componentType).MethodByName(goName); promoted {
		return reflect.Value{}, false
	}

	return reflect.ValueOf(w).Method(m.Index), true
}

// invoke calls method with JSON parameters, converted to its parameter types.
// A first context.Context parameter receives the request. The method may
// return nothing, a value, an error, or a value and an error.
func (lw *Livewire) invoke(ctx context.Context, method reflect.Value, params []json.RawMessage) (any, error) {
	values := make([]any, len(params))
	for i, raw := range params {
		v, err := decodeJSON(raw)
		if err != nil {
			return nil, err
		}
		values[i] = v
	}

	return lw.invokeValues(ctx, method, values, false)
}

// invokeValues calls method with values. Values that already have a
// parameter's type are passed as they are; JSON values are converted.
func (lw *Livewire) invokeValues(ctx context.Context, method reflect.Value, values []any, lenient bool) (any, error) {
	t := method.Type()
	in := make([]reflect.Value, 0, t.NumIn())
	next := 0
	for i := range t.NumIn() {
		pt := t.In(i)
		if i == 0 && pt == contextType {
			in = append(in, reflect.ValueOf(ctx))

			continue
		}
		if t.IsVariadic() && i == t.NumIn()-1 {
			elem := pt.Elem()
			for ; next < len(values); next++ {
				arg, err := lw.argument(elem, values[next])
				if err != nil {
					return nil, err
				}
				in = append(in, arg)
			}

			break
		}
		if next >= len(values) {
			in = append(in, reflect.Zero(pt))

			continue
		}
		arg, err := lw.argument(pt, values[next])
		if err != nil {
			if lenient {
				arg = reflect.Zero(pt)
			} else {
				return nil, err
			}
		}
		in = append(in, arg)
		next++
	}

	return results(method.Call(in))
}

// argument converts a value to a parameter of type t.
func (lw *Livewire) argument(t reflect.Type, value any) (reflect.Value, error) {
	if value != nil {
		v := reflect.ValueOf(value)
		if v.Type().AssignableTo(t) && !isJSONValue(value) {
			return v, nil
		}
	}
	arg := reflect.New(t).Elem()
	if !isJSONValue(value) {
		return arg, assignValue(lw, arg, value)
	}
	if err := lw.hydrate(arg, value); err != nil {
		return arg, err
	}

	return arg, nil
}

// isJSONValue reports whether v came from decoding JSON.
func isJSONValue(v any) bool {
	switch v.(type) {
	case nil, string, bool, json.Number, []any, map[string]any:
		return true
	}

	return false
}

// results interprets a method's return values.
func results(out []reflect.Value) (any, error) {
	switch len(out) {
	case 0:
		return nil, nil
	case 1:
		if out[0].Type() == errorType {
			err, _ := out[0].Interface().(error)

			return nil, err
		}

		return out[0].Interface(), nil
	default:
		var err error
		if last := out[len(out)-1]; last.Type() == errorType {
			err, _ = last.Interface().(error)
		}

		return out[0].Interface(), err
	}
}

// callNamed calls the component's method name if it has one, for the
// property-specific hooks such as UpdatedTitle. Missing methods are fine.
func callNamed(lw *Livewire, ctx context.Context, w Wired, name string, args ...any) error {
	t := reflect.TypeOf(w)
	m, ok := t.MethodByName(name)
	if !ok {
		return nil
	}
	_, err := lw.invokeValues(ctx, reflect.ValueOf(w).Method(m.Index), args, true)

	return err
}

// listenerNames returns the events the component listens for.
func listenerNames(w Wired) []string {
	l, ok := w.(Listener)
	if !ok {
		return nil
	}

	return slices.Sorted(maps.Keys(l.Listeners()))
}

// dispatchToListener runs the action that listens for an event, as
// SupportEvents handles __dispatch.
func (lw *Livewire) dispatchToListener(r *web.Request, w Wired, params []json.RawMessage) (any, error) {
	c := w.livewireComponent()
	if len(params) < 1 {
		return nil, fmt.Errorf("livewire: __dispatch needs an event name")
	}
	var event string
	if err := json.Unmarshal(params[0], &event); err != nil {
		return nil, err
	}
	l, ok := w.(Listener)
	if !ok {
		return nil, &EventHandlerNotFoundError{Event: event, Component: c.name}
	}
	methodName, ok := l.Listeners()[event]
	if !ok {
		return nil, &EventHandlerNotFoundError{Event: event, Component: c.name}
	}
	if methodName == "$refresh" {
		return nil, nil
	}

	var args []json.RawMessage
	if len(params) > 1 {
		decoded, err := decodeJSON(params[1])
		if err != nil {
			return nil, err
		}
		switch p := decoded.(type) {
		case []any:
			for _, v := range p {
				raw, _ := json.Marshal(v)
				args = append(args, raw)
			}
		case map[string]any:
			// Named parameters: a listener that takes a single struct or
			// map receives them all, and others receive them in order.
			args, err = namedArgs(w, methodName, params[1])
			if err != nil {
				return nil, err
			}
		}
	}

	method, ok := actionMethod(w, methodName)
	if !ok {
		if caller, isCaller := w.(MethodCaller); isCaller {
			result, found, err := caller.LivewireCall(r, methodName, args)
			if found {
				return result, err
			}
		}

		return nil, &EventHandlerNotFoundError{Event: event, Component: c.name}
	}

	return lw.invoke(r, method, args)
}

// namedArgs turns an event's named parameters into a listener's arguments.
func namedArgs(w Wired, methodName string, raw json.RawMessage) ([]json.RawMessage, error) {
	if method, ok := actionMethod(w, methodName); ok {
		t := method.Type()
		var takes []reflect.Type
		for i := range t.NumIn() {
			if i == 0 && t.In(i) == contextType {
				continue
			}
			takes = append(takes, t.In(i))
		}
		if len(takes) == 1 {
			k := takes[0].Kind()
			if k == reflect.Pointer {
				k = takes[0].Elem().Kind()
			}
			if k == reflect.Struct || k == reflect.Map || k == reflect.Interface {
				return []json.RawMessage{raw}, nil
			}
		}
	}
	members, err := orderedObject(raw)
	if err != nil {
		return nil, err
	}
	args := make([]json.RawMessage, len(members))
	for i, m := range members {
		args[i], _ = json.Marshal(m.Value)
	}

	return args, nil
}

// MethodNotFoundError is a call of an action the component doesn't have, or
// of a method the browser may not call.
type MethodNotFoundError struct {
	Method    string
	Component string
}

func (e *MethodNotFoundError) Error() string {
	return fmt.Sprintf("livewire: unable to call component method. Public method [%s] not found on component: [%s]", e.Method, e.Component)
}

// EventHandlerNotFoundError is an event dispatched to a component that
// doesn't listen for it.
type EventHandlerNotFoundError struct {
	Event     string
	Component string
}

func (e *EventHandlerNotFoundError) Error() string {
	return fmt.Sprintf("livewire: unable to find an event handler for [%s] on component: [%s]", e.Event, e.Component)
}
