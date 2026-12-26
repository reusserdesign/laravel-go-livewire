package livewire

import (
	"bytes"
	"encoding"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"math"
	"reflect"
	"strconv"
	"strings"
	"time"
)

// Synthesizer carries a Go type the default conversion doesn't fit across
// the wire, as Livewire's synthesizers carry PHP objects. Register one with
// [Config.Synthesizers]. Types that implement json.Marshaler and
// json.Unmarshaler need no synthesizer.
type Synthesizer interface {
	// Key names the synthesizer in snapshots, such as "money".
	Key() string
	// Match reports whether the synthesizer handles values of type t.
	Match(t reflect.Type) bool
	// Dehydrate returns v's value for the browser and any metadata to keep
	// alongside it in the snapshot.
	Dehydrate(v reflect.Value) (value any, meta map[string]any, err error)
	// Hydrate sets target from a value the browser sent, which JSON
	// decoded with numbers as json.Number.
	Hydrate(target reflect.Value, value any) error
}

var (
	timeType          = reflect.TypeFor[time.Time]()
	uploadPtrType     = reflect.TypeFor[*TemporaryUpload]()
	uploadSliceType   = reflect.TypeFor[[]*TemporaryUpload]()
	jsonMarshalerType = reflect.TypeFor[json.Marshaler]()
	jsonUnmarshalType = reflect.TypeFor[json.Unmarshaler]()
	textMarshalerType = reflect.TypeFor[encoding.TextMarshaler]()
	textUnmarshalType = reflect.TypeFor[encoding.TextUnmarshaler]()
)

// meta builds the metadata half of a synthetic tuple.
func meta(key string) map[string]any {
	return map[string]any{"s": key}
}

// isTuple reports whether v is a synthetic tuple: [value, {"s": key}].
func isTuple(v any) bool {
	list, ok := v.([]any)
	if !ok || len(list) != 2 {
		return false
	}
	m, ok := list[1].(map[string]any)
	if !ok {
		return false
	}
	_, ok = m["s"]

	return ok
}

// untuple returns the value half of a synthetic tuple, or v itself.
func untuple(v any) any {
	if isTuple(v) {
		return v.([]any)[0]
	}

	return v
}

// stripTuples returns v with every synthetic tuple inside it replaced by its
// value, and json.Numbers as int64 or float64.
func stripTuples(v any) any {
	v = untuple(v)
	switch node := v.(type) {
	case []any:
		out := make([]any, len(node))
		for i, child := range node {
			out[i] = stripTuples(child)
		}

		return out
	case map[string]any:
		out := make(map[string]any, len(node))
		for k, child := range node {
			out[k] = stripTuples(child)
		}

		return out
	case json.Number:
		if n, err := node.Int64(); err == nil {
			return n
		}
		if f, err := node.Float64(); err == nil {
			return f
		}

		return node.String()
	}

	return v
}

// dehydrate converts v to its wire form: primitives as themselves, and lists,
// maps, structs, and special types as synthetic tuples.
func (lw *Livewire) dehydrate(v reflect.Value) (any, error) {
	if !v.IsValid() {
		return nil, nil
	}
	t := v.Type()
	if lw != nil {
		for _, s := range lw.config.Synthesizers {
			if s.Match(t) {
				value, m, err := s.Dehydrate(v)
				if err != nil {
					return nil, err
				}
				if m == nil {
					m = map[string]any{}
				}
				m["s"] = s.Key()

				return []any{value, m}, nil
			}
		}
	}

	switch t {
	case timeType:
		tm := v.Interface().(time.Time)
		if tm.IsZero() {
			return nil, nil
		}

		return []any{tm.Format(time.RFC3339), map[string]any{"s": "cbn", "type": "native"}}, nil
	case uploadPtrType:
		if v.IsNil() {
			return nil, nil
		}

		return []any{"livewire-file:" + lw.signPath(v.Interface().(*TemporaryUpload).Filename), meta("fil")}, nil
	case uploadSliceType:
		uploads := v.Interface().([]*TemporaryUpload)
		if len(uploads) == 0 {
			return []any{[]any{}, meta("arr")}, nil
		}
		signed := make([]string, 0, len(uploads))
		for _, u := range uploads {
			if u != nil {
				signed = append(signed, lw.signPath(u.Filename))
			}
		}
		encoded, _ := json.Marshal(signed)

		return []any{"livewire-files:" + string(encoded), meta("fil")}, nil
	}

	if t.Kind() != reflect.Pointer && t.Kind() != reflect.Interface {
		if t.Implements(jsonMarshalerType) || reflect.PointerTo(t).Implements(jsonMarshalerType) {
			return marshalGeneric(v)
		}
		if t.Kind() != reflect.String && (t.Implements(textMarshalerType) || reflect.PointerTo(t).Implements(textMarshalerType)) {
			return marshalGeneric(v)
		}
	}

	switch t.Kind() {
	case reflect.Pointer, reflect.Interface:
		if v.IsNil() {
			return nil, nil
		}

		return lw.dehydrate(v.Elem())
	case reflect.Bool:
		return v.Bool(), nil
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		return v.Int(), nil
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64, reflect.Uintptr:
		return v.Uint(), nil
	case reflect.Float32, reflect.Float64:
		f := v.Float()
		if math.IsNaN(f) || math.IsInf(f, 0) {
			return nil, fmt.Errorf("livewire: %v can't be sent to the browser", f)
		}
		if f == 0 {
			// Normalize -0 so the checksum matches what the browser sends back.
			return float64(0), nil
		}
		if t.Kind() == reflect.Float32 {
			// Format float32 as float32 so 0.1 stays 0.1 rather than
			// 0.10000000149011612.
			parsed, _ := strconv.ParseFloat(strconv.FormatFloat(f, 'g', -1, 32), 64)

			return parsed, nil
		}

		return f, nil
	case reflect.String:
		return v.String(), nil
	case reflect.Slice:
		if t.Elem().Kind() == reflect.Uint8 {
			if v.IsNil() {
				return nil, nil
			}

			return base64.StdEncoding.EncodeToString(v.Bytes()), nil
		}
		fallthrough
	case reflect.Array:
		list := make([]any, v.Len())
		for i := range v.Len() {
			child, err := lw.dehydrate(v.Index(i))
			if err != nil {
				return nil, err
			}
			list[i] = child
		}

		return []any{list, meta("arr")}, nil
	case reflect.Map:
		m := make(map[string]any, v.Len())
		iter := v.MapRange()
		for iter.Next() {
			key, err := keyString(iter.Key())
			if err != nil {
				return nil, err
			}
			child, err := lw.dehydrate(iter.Value())
			if err != nil {
				return nil, err
			}
			m[key] = child
		}

		return []any{m, meta("arr")}, nil
	case reflect.Struct:
		m := map[string]any{}
		for _, p := range propsOf(t) {
			child, err := lw.dehydrate(v.FieldByIndex(p.Index))
			if err != nil {
				return nil, err
			}
			m[p.Name] = child
		}

		return []any{m, meta("std")}, nil
	}

	return nil, fmt.Errorf("livewire: properties of type %s are not supported", t)
}

// keyString converts a map key to its string form.
func keyString(k reflect.Value) (string, error) {
	switch k.Kind() {
	case reflect.String:
		return k.String(), nil
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		return strconv.FormatInt(k.Int(), 10), nil
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		return strconv.FormatUint(k.Uint(), 10), nil
	}
	if m, ok := k.Interface().(encoding.TextMarshaler); ok {
		text, err := m.MarshalText()

		return string(text), err
	}

	return "", fmt.Errorf("livewire: maps keyed by %s are not supported", k.Type())
}

// marshalGeneric dehydrates a value through its own JSON or text encoding.
func marshalGeneric(v reflect.Value) (any, error) {
	raw, err := json.Marshal(v.Interface())
	if err != nil {
		return nil, err
	}
	generic, err := decodeJSON(raw)
	if err != nil {
		return nil, err
	}

	return wrapGeneric(generic), nil
}

// wrapGeneric wraps the lists and objects of a decoded JSON tree in tuples.
func wrapGeneric(v any) any {
	switch node := v.(type) {
	case []any:
		for i, child := range node {
			node[i] = wrapGeneric(child)
		}

		return []any{node, meta("arr")}
	case map[string]any:
		for k, child := range node {
			node[k] = wrapGeneric(child)
		}

		return []any{node, meta("arr")}
	}

	return v
}

// decodeJSON decodes JSON with numbers as json.Number.
func decodeJSON(raw []byte) (any, error) {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var v any
	if err := dec.Decode(&v); err != nil {
		return nil, err
	}

	return v, nil
}

// hydrate sets target from data, a value from a snapshot or the browser,
// converting it to target's type as leniently as PHP casts: "5" from a text
// input sets an int to 5, and "" sets it to 0.
func (lw *Livewire) hydrate(target reflect.Value, data any) error {
	t := target.Type()
	if lw != nil {
		for _, s := range lw.config.Synthesizers {
			if s.Match(t) {
				return s.Hydrate(target, untuple(data))
			}
		}
	}
	value := untuple(data)

	switch t {
	case timeType:
		return hydrateTime(target, value)
	case uploadPtrType, uploadSliceType:
		return lw.hydrateUpload(target, value)
	}

	if value == nil {
		target.Set(reflect.Zero(t))

		return nil
	}

	switch t.Kind() {
	case reflect.Pointer:
		if s, ok := value.(string); ok && s == "" && t.Elem().Kind() != reflect.String {
			target.Set(reflect.Zero(t))

			return nil
		}
		elem := reflect.New(t.Elem())
		if !target.IsNil() {
			elem.Elem().Set(target.Elem())
		}
		if err := lw.hydrate(elem.Elem(), value); err != nil {
			return err
		}
		target.Set(elem)

		return nil
	case reflect.Interface:
		if t.NumMethod() != 0 {
			return fmt.Errorf("livewire: properties of interface type %s are not supported", t)
		}
		stripped := stripTuples(value)
		if stripped == nil {
			target.Set(reflect.Zero(t))
		} else {
			target.Set(reflect.ValueOf(stripped))
		}

		return nil
	}

	if reflect.PointerTo(t).Implements(jsonUnmarshalType) {
		raw, err := json.Marshal(stripTuples(value))
		if err != nil {
			return err
		}

		return json.Unmarshal(raw, target.Addr().Interface())
	}
	if s, ok := value.(string); ok && t.Kind() != reflect.String && reflect.PointerTo(t).Implements(textUnmarshalType) {
		return target.Addr().Interface().(encoding.TextUnmarshaler).UnmarshalText([]byte(s))
	}

	switch t.Kind() {
	case reflect.Bool:
		b, err := toBool(value)
		if err != nil {
			return err
		}
		target.SetBool(b)
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		n, err := toInt(value, t.Bits())
		if err != nil {
			return err
		}
		target.SetInt(n)
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64, reflect.Uintptr:
		n, err := toUint(value)
		if err != nil {
			return err
		}
		if target.OverflowUint(n) {
			return fmt.Errorf("livewire: %d is out of range for %s", n, t)
		}
		target.SetUint(n)
	case reflect.Float32, reflect.Float64:
		f, err := toFloat(value)
		if err != nil {
			return err
		}
		target.SetFloat(f)
	case reflect.String:
		target.SetString(toString(value))
	case reflect.Slice:
		if t.Elem().Kind() == reflect.Uint8 {
			if s, ok := value.(string); ok {
				b, err := base64.StdEncoding.DecodeString(s)
				if err != nil {
					return err
				}
				target.SetBytes(b)

				return nil
			}
		}
		list, err := toList(value)
		if err != nil {
			return fmt.Errorf("livewire: can't set a %s from %T", t, value)
		}
		out := reflect.MakeSlice(t, len(list), len(list))
		for i, child := range list {
			if err := lw.hydrate(out.Index(i), child); err != nil {
				return err
			}
		}
		target.Set(out)
	case reflect.Array:
		list, err := toList(value)
		if err != nil {
			return fmt.Errorf("livewire: can't set a %s from %T", t, value)
		}
		out := reflect.New(t).Elem()
		for i, child := range list {
			if i >= out.Len() {
				break
			}
			if err := lw.hydrate(out.Index(i), child); err != nil {
				return err
			}
		}
		target.Set(out)
	case reflect.Map:
		out := reflect.MakeMap(t)
		set := func(k string, child any) error {
			key, err := mapKey(t.Key(), k)
			if err != nil {
				return err
			}
			elem := reflect.New(t.Elem()).Elem()
			if err := lw.hydrate(elem, child); err != nil {
				return err
			}
			out.SetMapIndex(key, elem)

			return nil
		}
		switch node := value.(type) {
		case map[string]any:
			for k, child := range node {
				if err := set(k, child); err != nil {
					return err
				}
			}
		case []any:
			for i, child := range node {
				if err := set(strconv.Itoa(i), child); err != nil {
					return err
				}
			}
		default:
			return fmt.Errorf("livewire: can't set a %s from %T", t, value)
		}
		target.Set(out)
	case reflect.Struct:
		node, ok := value.(map[string]any)
		if !ok {
			return fmt.Errorf("livewire: can't set a %s from %T", t, value)
		}
		for _, p := range propsOf(t) {
			child, ok := node[p.Name]
			if !ok {
				continue
			}
			if err := lw.hydrate(target.FieldByIndex(p.Index), child); err != nil {
				return err
			}
		}
	default:
		return fmt.Errorf("livewire: properties of type %s are not supported", t)
	}

	return nil
}

func hydrateTime(target reflect.Value, value any) error {
	s, _ := value.(string)
	if value == nil || s == "" {
		target.Set(reflect.Zero(timeType))

		return nil
	}
	for _, layout := range []string{time.RFC3339Nano, "2006-01-02T15:04:05", "2006-01-02T15:04", "2006-01-02 15:04:05", "2006-01-02"} {
		if tm, err := time.Parse(layout, s); err == nil {
			target.Set(reflect.ValueOf(tm))

			return nil
		}
	}

	return fmt.Errorf("livewire: %q is not a date", s)
}

func toList(value any) ([]any, error) {
	switch node := value.(type) {
	case []any:
		return node, nil
	case map[string]any:
		// A list whose keys the browser sent as an object, such as a sparse
		// list of checkboxes.
		list := []any{}
		for k, child := range node {
			i, err := strconv.Atoi(k)
			if err != nil || i < 0 || i > len(node)+1000 {
				return nil, fmt.Errorf("livewire: %q is not a list index", k)
			}
			for len(list) <= i {
				list = append(list, nil)
			}
			list[i] = child
		}

		return list, nil
	}

	return nil, fmt.Errorf("livewire: not a list")
}

func toBool(value any) (bool, error) {
	switch v := value.(type) {
	case bool:
		return v, nil
	case string:
		switch strings.ToLower(strings.TrimSpace(v)) {
		case "1", "true", "on", "yes":
			return true, nil
		case "", "0", "false", "off", "no":
			return false, nil
		}
	case json.Number:
		f, err := v.Float64()

		return f != 0, err
	case float64:
		return v != 0, nil
	case int64:
		return v != 0, nil
	case int:
		return v != 0, nil
	}

	return false, fmt.Errorf("livewire: can't use %v as a bool", value)
}

func toInt(value any, bits int) (int64, error) {
	var n int64
	switch v := value.(type) {
	case json.Number:
		if i, err := v.Int64(); err == nil {
			n = i
		} else if f, err := v.Float64(); err == nil {
			return floatToInt(f, bits)
		} else {
			return 0, fmt.Errorf("livewire: %s is not a whole number", v)
		}
	case float64:
		return floatToInt(v, bits)
	case int64:
		n = v
	case int:
		n = int64(v)
	case bool:
		if v {
			n = 1
		}
	case string:
		s := strings.TrimSpace(v)
		if s == "" {
			return 0, nil
		}
		i, err := strconv.ParseInt(s, 10, 64)
		if err != nil {
			f, ferr := strconv.ParseFloat(s, 64)
			if ferr != nil {
				return 0, fmt.Errorf("livewire: %q is not a whole number", v)
			}

			return floatToInt(f, bits)
		}
		n = i
	default:
		return 0, fmt.Errorf("livewire: can't use %T as a number", value)
	}
	if bits < 64 {
		limit := int64(1) << (bits - 1)
		if n < -limit || n >= limit {
			return 0, fmt.Errorf("livewire: %d is out of range", n)
		}
	}

	return n, nil
}

// floatToInt converts a whole number to an integer of the given size. Go
// leaves the conversion of a float outside int64's range undefined, so the
// range is checked first.
func floatToInt(f float64, bits int) (int64, error) {
	if f != math.Trunc(f) {
		return 0, fmt.Errorf("livewire: %v is not a whole number", f)
	}
	if limit := math.Ldexp(1, bits-1); f < -limit || f >= limit {
		return 0, fmt.Errorf("livewire: %v is out of range", f)
	}

	return int64(f), nil
}

// toUint is toInt for unsigned integers, whose upper half int64 can't hold.
func toUint(value any) (uint64, error) {
	var s string
	switch v := value.(type) {
	case json.Number:
		s = v.String()
	case string:
		s = strings.TrimSpace(v)
	}
	if n, err := strconv.ParseUint(s, 10, 64); err == nil {
		return n, nil
	}
	n, err := toInt(value, 64)
	if err != nil {
		return 0, err
	}
	if n < 0 {
		return 0, fmt.Errorf("livewire: %d is out of range", n)
	}

	return uint64(n), nil
}

func toFloat(value any) (float64, error) {
	switch v := value.(type) {
	case json.Number:
		return v.Float64()
	case float64:
		return v, nil
	case int64:
		return float64(v), nil
	case int:
		return float64(v), nil
	case bool:
		if v {
			return 1, nil
		}

		return 0, nil
	case string:
		s := strings.TrimSpace(v)
		if s == "" {
			return 0, nil
		}

		return strconv.ParseFloat(s, 64)
	}

	return 0, fmt.Errorf("livewire: can't use %T as a number", value)
}

func toString(value any) string {
	switch v := value.(type) {
	case string:
		return v
	case json.Number:
		return v.String()
	case bool:
		if v {
			return "1"
		}

		return ""
	case float64:
		return strconv.FormatFloat(v, 'f', -1, 64)
	case int64:
		return strconv.FormatInt(v, 10)
	}

	return fmt.Sprint(value)
}
