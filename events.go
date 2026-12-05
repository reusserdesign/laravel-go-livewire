package livewire

// Event is a browser event a component dispatched. By default every
// component on the page that listens for it receives it, and so does
// window, where Alpine can listen with x-on:name.window.
type Event struct {
	name      string
	params    any
	self      bool
	component string
	ref       string
	el        string
}

func newEvent(name string, params []any) *Event {
	e := &Event{name: name}
	if len(params) == 1 {
		if named, ok := params[0].(Params); ok {
			e.params = map[string]any(named)

			return e
		}
	}
	if params == nil {
		params = []any{}
	}
	e.params = params

	return e
}

// Name returns the event's name.
func (e *Event) Name() string { return e.name }

// Params returns the event's parameters: a list, or a map of named ones.
func (e *Event) Params() any { return e.params }

// Self sends the event only to the component that dispatched it.
func (e *Event) Self() *Event {
	e.self = true

	return e
}

// To sends the event only to components registered as name.
func (e *Event) To(name string) *Event {
	e.component = name

	return e
}

// Ref sends the event only to the child component with wire:ref="ref".
func (e *Event) Ref(ref string) *Event {
	e.ref = ref

	return e
}

// El sends the event only to the elements matching a CSS selector.
func (e *Event) El(selector string) *Event {
	e.el = selector

	return e
}

// IsSelf reports whether the event goes only to its own component.
func (e *Event) IsSelf() bool { return e.self }

// Component returns the component name the event goes to, or "".
func (e *Event) Component() string { return e.component }

// serialize returns the event as the dispatches effect carries it.
func (e *Event) serialize() map[string]any {
	out := map[string]any{"name": e.name, "params": e.params}
	if e.self {
		out["self"] = true
	}
	if e.component != "" {
		out["component"] = e.component
	}
	if e.ref != "" {
		out["ref"] = e.ref
	}
	if e.el != "" {
		out["el"] = e.el
	}

	return out
}
