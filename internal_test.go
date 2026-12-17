package livewire

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
)

func TestInsertAttributes(t *testing.T) {
	got, err := insertAttributes("\n  <div class=\"a\">x</div>", [2]string{"wire:id", `a"b`})
	if err != nil || got != "\n  <div wire:id=\"a&#34;b\" class=\"a\">x</div>" {
		t.Fatalf("got %q, %v", got, err)
	}
	if _, err := insertAttributes("just text", [2]string{"a", "b"}); err != ErrRootTagMissing {
		t.Fatalf("got %v", err)
	}
}

func TestComponentNames(t *testing.T) {
	cases := map[string][4]string{
		"counter":           {"counter", "Counter", "counter.go", "counter"},
		"posts.create-form": {"posts.create-form", "PostsCreateForm", "posts_create_form.go", "posts/create-form"},
		"Posts.CreateForm":  {"posts.create-form", "PostsCreateForm", "posts_create_form.go", "posts/create-form"},
		"admin/user_list":   {"admin.user-list", "AdminUserList", "admin_user_list.go", "admin/user-list"},
	}
	for in, want := range cases {
		name, typ, file, view, err := componentNames(in)
		if err != nil || [4]string{name, typ, file, view} != want {
			t.Errorf("%s: got %v %v", in, [4]string{name, typ, file, view}, err)
		}
	}
	for _, bad := range []string{"", "1abc", "a..b", "my test"} {
		if _, _, _, _, err := componentNames(bad); err == nil {
			t.Errorf("%q: want an error", bad)
		}
	}
}

func TestChecksumIgnoresChildrenAndEncoding(t *testing.T) {
	lw := &Livewire{key: []byte("secret")}
	data := map[string]any{"n": int64(1), "f": 0.1, "s": "<b>&"}
	a, err := lw.checksum(data, map[string]any{"id": "x", "children": map[string]any{}})
	if err != nil {
		t.Fatal(err)
	}
	b, _ := lw.checksum(map[string]any{"s": "<b>&", "f": 0.1, "n": 1.0}, map[string]any{"id": "x", "children": map[string]any{"k": []any{"div", "y"}}})
	if a != b {
		t.Fatal("checksum depends on children or number encoding")
	}
	c, _ := lw.checksum(map[string]any{"n": int64(2), "f": 0.1, "s": "<b>&"}, map[string]any{"id": "x"})
	if a == c {
		t.Fatal("checksum ignores data")
	}
	other := &Livewire{key: []byte("other")}
	if d, _ := other.checksum(data, map[string]any{"id": "x"}); d == a {
		t.Fatal("checksum ignores the key")
	}
}

func TestParams(t *testing.T) {
	p := Params{"n": "12", "f": 3.0, "b": "on", "s": 5}
	if p.Int("n") != 12 || p.Int("f") != 3 || !p.Bool("b") || p.String("s") != "5" || p.Has("x") || p.Int("x") != 0 {
		t.Fatalf("params helpers: %v", p)
	}
}

func TestEventSerialization(t *testing.T) {
	e := newEvent("saved", []any{Params{"id": 1}}).To("list").Ref("r").El("#x")
	got := e.serialize()
	want := map[string]any{"name": "saved", "params": map[string]any{"id": 1}, "component": "list", "ref": "r", "el": "#x"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v", got)
	}
	if p := newEvent("x", nil).serialize()["params"]; !reflect.DeepEqual(p, []any{}) {
		t.Fatalf("empty params = %#v", p)
	}
	if e.Name() != "saved" || e.Component() != "list" || e.IsSelf() || !reflect.DeepEqual(e.Params(), map[string]any{"id": 1}) {
		t.Fatalf("accessors = %q %q %v %v", e.Name(), e.Component(), e.IsSelf(), e.Params())
	}
	self := newEvent("moved", []any{1, "two"}).Self()
	if !self.IsSelf() || self.Component() != "" || !reflect.DeepEqual(self.Params(), []any{1, "two"}) || self.serialize()["self"] != true {
		t.Fatalf("self event = %v", self.serialize())
	}
}

func TestSignedUploadPaths(t *testing.T) {
	lw := &Livewire{key: []byte("k")}
	signed := lw.signPath("abc.bin")
	if name, ok := lw.pathFromSigned(signed); !ok || name != "abc.bin" {
		t.Fatalf("got %q %v", name, ok)
	}
	for _, bad := range []string{"abc.bin", "00000000:abc.bin", strings.Replace(signed, "abc", "../x", 1)} {
		if _, ok := lw.pathFromSigned(bad); ok {
			t.Errorf("%q verified", bad)
		}
	}
}

func TestProtectedMethods(t *testing.T) {
	for _, name := range []string{"Mount", "UpdatedTitle", "HydrateCount", "LivewireCall", "Render"} {
		if !protectedMethod(name) {
			t.Errorf("%s isn't protected", name)
		}
	}
	if protectedMethod("Save") {
		t.Error("Save is protected")
	}
}

// The browser sends wire:model values as strings, numbers, and booleans
// regardless of the property's type, so each conversion accepts what an
// input element can send and refuses what would lose information.
func TestInputConversions(t *testing.T) {
	bools := map[any]bool{true: true, "on": true, " YES ": true, "1": true, "": false, "off": false, "no": false, json.Number("0"): false, json.Number("2"): true, 0.0: false, 1.5: true, int64(0): false, 3: true}
	for in, want := range bools {
		if got, err := toBool(in); err != nil || got != want {
			t.Errorf("toBool(%#v) = %v, %v; want %v", in, got, err, want)
		}
	}
	for _, bad := range []any{"maybe", []any{}, nil} {
		if _, err := toBool(bad); err == nil {
			t.Errorf("toBool(%#v) didn't fail", bad)
		}
	}

	ints := map[any]int64{json.Number("7"): 7, json.Number("7.0"): 7, 4.0: 4, int64(-3): -3, 9: 9, true: 1, false: 0, " 12 ": 12, "": 0, "5.0": 5}
	for in, want := range ints {
		if got, err := toInt(in, 64); err != nil || got != want {
			t.Errorf("toInt(%#v) = %v, %v; want %v", in, got, err, want)
		}
	}
	for _, bad := range []any{json.Number("1.5"), 2.5, "1.5", "abc", []any{}} {
		if _, err := toInt(bad, 64); err == nil {
			t.Errorf("toInt(%#v) didn't fail", bad)
		}
	}
	if _, err := toInt("128", 8); err == nil {
		t.Error("toInt didn't refuse a value out of range for int8")
	}
	if n, err := toInt("-128", 8); err != nil || n != -128 {
		t.Errorf("toInt(-128, 8) = %v, %v", n, err)
	}

	floats := map[any]float64{json.Number("1.5"): 1.5, 2.5: 2.5, int64(2): 2, 3: 3, true: 1, false: 0, " 0.25 ": 0.25, "": 0}
	for in, want := range floats {
		if got, err := toFloat(in); err != nil || got != want {
			t.Errorf("toFloat(%#v) = %v, %v; want %v", in, got, err, want)
		}
	}
	for _, bad := range []any{"abc", []any{}} {
		if _, err := toFloat(bad); err == nil {
			t.Errorf("toFloat(%#v) didn't fail", bad)
		}
	}

	strs := map[any]string{"a": "a", json.Number("1.50"): "1.50", true: "1", false: "", 0.5: "0.5", 3.0: "3", int64(42): "42", 7: "7"}
	for in, want := range strs {
		if got := toString(in); got != want {
			t.Errorf("toString(%#v) = %q; want %q", in, got, want)
		}
	}

	if list, err := toList([]any{"a"}); err != nil || !reflect.DeepEqual(list, []any{"a"}) {
		t.Errorf("toList(list) = %v, %v", list, err)
	}
	// A sparse list arrives as an object keyed by index.
	if list, err := toList(map[string]any{"2": "c", "0": "a"}); err != nil || !reflect.DeepEqual(list, []any{"a", nil, "c"}) {
		t.Errorf("toList(object) = %#v, %v", list, err)
	}
	for _, bad := range []any{map[string]any{"x": 1}, map[string]any{"-1": 1}, map[string]any{"5000": 1}, "abc"} {
		if _, err := toList(bad); err == nil {
			t.Errorf("toList(%#v) didn't fail", bad)
		}
	}
}
