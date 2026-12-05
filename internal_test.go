package livewire

import (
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
