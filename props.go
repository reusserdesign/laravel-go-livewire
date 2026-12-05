package livewire

import (
	"fmt"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"sync"
)

// A prop is one of a component's properties: an exported field of its state
// struct. Its wire name is the name in its wire tag, else its json tag, else
// the field's own name, so validation errors, which use json names, line up
// with wire:model.
type prop struct {
	Name   string
	Field  string
	Index  []int
	Locked bool
	Type   reflect.Type
}

var (
	componentType = reflect.TypeFor[Component]()
	propCache     sync.Map // reflect.Type -> []prop
)

// stateOf returns a pointer to the struct that holds w's properties.
func stateOf(w Wired) any {
	if s, ok := w.(StateHolder); ok {
		return s.LivewireState()
	}

	return w
}

// stateValue returns the addressable struct that holds w's properties.
func stateValue(w Wired) (reflect.Value, error) {
	v := reflect.ValueOf(stateOf(w))
	if v.Kind() != reflect.Pointer || v.IsNil() || v.Elem().Kind() != reflect.Struct {
		return reflect.Value{}, fmt.Errorf("livewire: the state of %s must be a pointer to a struct", typeName(w))
	}

	return v.Elem(), nil
}

// propsOf returns the properties of struct type t.
func propsOf(t reflect.Type) []prop {
	if cached, ok := propCache.Load(t); ok {
		return cached.([]prop)
	}
	props := collectProps(t, nil)
	propCache.Store(t, props)

	return props
}

func collectProps(t reflect.Type, index []int) []prop {
	var props []prop
	for i := range t.NumField() {
		f := t.Field(i)
		if f.Type == componentType || (f.Anonymous && f.Type.Kind() == reflect.Pointer && f.Type.Elem() == componentType) {
			continue
		}
		if !f.IsExported() {
			continue
		}
		name, locked, skip := wireName(f)
		if skip {
			continue
		}
		at := append(slices.Clone(index), i)
		if f.Anonymous && f.Type.Kind() == reflect.Struct && f.Tag.Get("wire") == "" && f.Tag.Get("json") == "" {
			props = append(props, collectProps(f.Type, at)...)

			continue
		}
		props = append(props, prop{Name: name, Field: f.Name, Index: at, Locked: locked, Type: f.Type})
	}

	return props
}

// wireName returns a field's wire name, whether its wire tag locks it, and
// whether it is no property at all.
func wireName(f reflect.StructField) (name string, locked, skip bool) {
	if tag, ok := f.Tag.Lookup("wire"); ok {
		parts := strings.Split(tag, ",")
		if parts[0] == "-" {
			return "", false, true
		}
		name = parts[0]
		locked = slices.Contains(parts[1:], "locked")
	}
	if name == "" {
		if tag, ok := f.Tag.Lookup("json"); ok {
			jsonName, _, _ := strings.Cut(tag, ",")
			if jsonName == "-" {
				return "", false, true
			}
			name = jsonName
		}
	}
	if name == "" {
		name = f.Name
	}

	return name, locked, false
}

// findProp returns the property of struct type t named name on the wire.
func findProp(t reflect.Type, name string) (prop, bool) {
	for _, p := range propsOf(t) {
		if p.Name == name {
			return p, true
		}
	}

	return prop{}, false
}

// removal is the value the browser sends to remove a nested key, such as an
// item a wire:model list dropped.
const removal = "__rm__"

// splitPath splits a dotted property path.
func splitPath(path string) []string {
	return strings.Split(path, ".")
}

// setPath sets the value at the dotted path segs below v, converting data,
// a JSON value, to the type it lands in.
func (lw *Livewire) setPath(v reflect.Value, segs []string, data any) error {
	if len(segs) == 0 {
		return lw.hydrate(v, data)
	}
	seg, rest := segs[0], segs[1:]
	last := len(rest) == 0
	remove := last && data == removal

	switch v.Kind() {
	case reflect.Pointer:
		if v.IsNil() {
			v.Set(reflect.New(v.Type().Elem()))
		}

		return lw.setPath(v.Elem(), segs, data)

	case reflect.Interface:
		updated, err := setGeneric(v.Interface(), segs, untuple(data))
		if err != nil {
			return err
		}
		if updated == nil {
			v.Set(reflect.Zero(v.Type()))

			return nil
		}
		v.Set(reflect.ValueOf(updated))

		return nil

	case reflect.Struct:
		p, ok := findProp(v.Type(), seg)
		if !ok {
			return &PropertyNotFoundError{Property: seg}
		}
		field := v.FieldByIndex(p.Index)
		if remove {
			field.Set(reflect.Zero(field.Type()))

			return nil
		}

		return lw.setPath(field, rest, data)

	case reflect.Map:
		key, err := mapKey(v.Type().Key(), seg)
		if err != nil {
			return err
		}
		if remove {
			if !v.IsNil() {
				v.SetMapIndex(key, reflect.Value{})
			}

			return nil
		}
		if v.IsNil() {
			v.Set(reflect.MakeMap(v.Type()))
		}
		elem := reflect.New(v.Type().Elem()).Elem()
		if existing := v.MapIndex(key); existing.IsValid() {
			elem.Set(existing)
		}
		if err := lw.setPath(elem, rest, data); err != nil {
			return err
		}
		v.SetMapIndex(key, elem)

		return nil

	case reflect.Slice:
		i, err := strconv.Atoi(seg)
		if err != nil || i < 0 {
			return fmt.Errorf("livewire: %q is not a list index", seg)
		}
		if remove {
			if i < v.Len() {
				v.Set(reflect.AppendSlice(v.Slice(0, i), v.Slice(i+1, v.Len())))
			}

			return nil
		}
		if i >= v.Len() {
			if i > v.Len()+1000 {
				return fmt.Errorf("livewire: the list index %d is too far past the end of the list", i)
			}
			grown := reflect.MakeSlice(v.Type(), i+1, i+1)
			reflect.Copy(grown, v)
			v.Set(grown)
		}

		return lw.setPath(v.Index(i), rest, data)

	case reflect.Array:
		i, err := strconv.Atoi(seg)
		if err != nil || i < 0 || i >= v.Len() {
			return fmt.Errorf("livewire: %q is not an index of the array", seg)
		}

		return lw.setPath(v.Index(i), rest, data)
	}

	return fmt.Errorf("livewire: can't set %q inside a %s", seg, v.Type())
}

// getPath returns the value at the dotted path segs below v.
func getPath(v reflect.Value, segs []string) (reflect.Value, bool) {
	for _, seg := range segs {
		for v.Kind() == reflect.Pointer || v.Kind() == reflect.Interface {
			if v.IsNil() {
				return reflect.Value{}, false
			}
			v = v.Elem()
		}
		switch v.Kind() {
		case reflect.Struct:
			p, ok := findProp(v.Type(), seg)
			if !ok {
				return reflect.Value{}, false
			}
			v = v.FieldByIndex(p.Index)
		case reflect.Map:
			key, err := mapKey(v.Type().Key(), seg)
			if err != nil {
				return reflect.Value{}, false
			}
			v = v.MapIndex(key)
			if !v.IsValid() {
				return reflect.Value{}, false
			}
		case reflect.Slice, reflect.Array:
			i, err := strconv.Atoi(seg)
			if err != nil || i < 0 || i >= v.Len() {
				return reflect.Value{}, false
			}
			v = v.Index(i)
		default:
			return reflect.Value{}, false
		}
	}

	return v, true
}

// mapKey converts a path segment to a map key of type t.
func mapKey(t reflect.Type, seg string) (reflect.Value, error) {
	key := reflect.New(t).Elem()
	switch t.Kind() {
	case reflect.String:
		key.SetString(seg)
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		n, err := strconv.ParseInt(seg, 10, t.Bits())
		if err != nil {
			return key, fmt.Errorf("livewire: %q is not a valid %s key", seg, t)
		}
		key.SetInt(n)
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		n, err := strconv.ParseUint(seg, 10, t.Bits())
		if err != nil {
			return key, fmt.Errorf("livewire: %q is not a valid %s key", seg, t)
		}
		key.SetUint(n)
	default:
		if u, ok := key.Addr().Interface().(interface{ UnmarshalText([]byte) error }); ok {
			if err := u.UnmarshalText([]byte(seg)); err != nil {
				return key, err
			}

			return key, nil
		}

		return key, fmt.Errorf("livewire: maps keyed by %s are not supported", t)
	}

	return key, nil
}

// setGeneric sets the value at segs inside a tree of map[string]any and
// []any, as JSON decodes into an `any` field, and returns the new tree.
func setGeneric(cur any, segs []string, data any) (any, error) {
	if len(segs) == 0 {
		return stripTuples(data), nil
	}
	seg, rest := segs[0], segs[1:]
	remove := len(rest) == 0 && data == removal
	switch node := cur.(type) {
	case []any:
		i, err := strconv.Atoi(seg)
		if err != nil || i < 0 {
			return nil, fmt.Errorf("livewire: %q is not a list index", seg)
		}
		if remove {
			if i < len(node) {
				node = slices.Delete(node, i, i+1)
			}

			return node, nil
		}
		if i > len(node)+1000 {
			return nil, fmt.Errorf("livewire: the list index %d is too far past the end of the list", i)
		}
		for len(node) <= i {
			node = append(node, nil)
		}
		child, err := setGeneric(node[i], rest, data)
		if err != nil {
			return nil, err
		}
		node[i] = child

		return node, nil
	case map[string]any:
		if remove {
			delete(node, seg)

			return node, nil
		}
		child, err := setGeneric(node[seg], rest, data)
		if err != nil {
			return nil, err
		}
		node[seg] = child

		return node, nil
	default:
		if remove {
			return cur, nil
		}
		fresh := map[string]any{}
		child, err := setGeneric(nil, rest, data)
		if err != nil {
			return nil, err
		}
		fresh[seg] = child

		return fresh, nil
	}
}

// PropertyNotFoundError is an update or $set of a property the component
// doesn't have.
type PropertyNotFoundError struct {
	Property  string
	Component string
}

func (e *PropertyNotFoundError) Error() string {
	if e.Component == "" {
		return fmt.Sprintf("livewire: property [%s] not found", e.Property)
	}

	return fmt.Sprintf("livewire: property [$%s] not found on component: [%s]", e.Property, e.Component)
}

// LockedPropertyError is an update of a locked property, which the browser
// may not change.
type LockedPropertyError struct {
	Property string
}

func (e *LockedPropertyError) Error() string {
	return fmt.Sprintf("livewire: cannot update locked property: [%s]", e.Property)
}
