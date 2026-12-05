// Package livewiretest tests Livewire components the way Livewire::test()
// does: mount a component, set its properties, call its actions, and assert
// on its HTML, state, events, redirects, and validation errors.
//
// Every step goes through the real endpoints with livewire.js's wire
// protocol, so a passing test means the browser would see the same:
//
//	func TestCounterIncrements(t *testing.T) {
//		livewiretest.Test(t, tests.New(t), "counter").
//			AssertSet("count", 0).
//			Call("increment").
//			AssertSet("count", 1).
//			AssertSee("1")
//	}
//
// Mounting a component from a test needs the application's APP_ENV to be
// testing, as laraveltest sets it.
package livewiretest

import (
	"bytes"
	"encoding/json"
	"fmt"
	"html"
	"net/http"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"

	"go.laravel.com/laraveltest"
	"go.laravel.com/webtest"

	livewire "github.com/reusserdesign/laravel-go-livewire"
)

// Testable is a mounted component under test. Its methods return it, so
// steps and assertions chain.
type Testable struct {
	t      testing.TB
	client *laraveltest.Client
	name   string

	html     string
	snapshot string
	data     map[string]any
	memo     map[string]any
	effects  map[string]any

	status    int
	body      string
	cause     error
	unchecked bool
}

// Test mounts the component registered as name with params, as
// Livewire::test() does, and fails the test if it can't.
func Test(t testing.TB, client *laraveltest.Client, name string, params ...livewire.Params) *Testable {
	t.Helper()
	merged := livewire.Params{}
	for _, p := range params {
		for k, v := range p {
			merged[k] = v
		}
	}
	tb := &Testable{t: t, client: client.WithHeader("Sec-Fetch-Site", "same-origin"), name: name}
	t.Cleanup(func() {
		if tb.unchecked {
			t.Errorf("livewiretest: a request to %s failed with status %d and no assertion checked it: %v\n%s", name, tb.status, tb.cause, tb.body)
		}
	})

	res := tb.client.PostJSON(client.Route("livewire.testing.mount"), map[string]any{"name": name, "params": merged})
	if res.Status != http.StatusOK {
		tb.fail(res)
		t.Fatalf("livewiretest: mounting %s failed with status %d: %v\n%s", name, res.Status, res.Cause, res.Body)

		return tb
	}
	var mounted struct {
		HTML     string          `json:"html"`
		Snapshot json.RawMessage `json:"snapshot"`
		Effects  map[string]any  `json:"effects"`
	}
	if err := json.Unmarshal([]byte(res.Body), &mounted); err != nil {
		t.Fatalf("livewiretest: mounting %s returned %s", name, res.Body)
	}
	tb.status = res.Status
	tb.html = mounted.HTML
	tb.effects = mounted.Effects
	tb.setSnapshot(string(mounted.Snapshot))

	return tb
}

func (tb *Testable) setSnapshot(encoded string) {
	tb.snapshot = encoded
	var snap struct {
		Data map[string]any `json:"data"`
		Memo map[string]any `json:"memo"`
	}
	dec := json.NewDecoder(strings.NewReader(encoded))
	dec.UseNumber()
	if err := dec.Decode(&snap); err != nil {
		tb.t.Fatalf("livewiretest: the snapshot of %s doesn't decode: %v", tb.name, err)
	}
	tb.data = snap.Data
	tb.memo = snap.Memo
}

func (tb *Testable) fail(res *webtest.Response) {
	tb.status = res.Status
	tb.body = res.Body
	tb.cause = res.Cause
	tb.unchecked = true
}

// update sends an update with updates and calls, as the browser does.
func (tb *Testable) update(updates map[string]any, calls []map[string]any) *Testable {
	tb.t.Helper()
	if updates == nil {
		updates = map[string]any{}
	}
	if calls == nil {
		calls = []map[string]any{}
	}
	payload := map[string]any{
		"_token": "",
		"components": []any{map[string]any{
			"snapshot": tb.snapshot,
			"updates":  updates,
			"calls":    calls,
		}},
	}
	res := tb.client.WithHeader("X-Livewire", "1").PostJSON(tb.client.Route("livewire.update"), payload)
	if res.Status != http.StatusOK {
		tb.fail(res)

		return tb
	}
	var body struct {
		Components []struct {
			Snapshot string         `json:"snapshot"`
			Effects  map[string]any `json:"effects"`
		} `json:"components"`
	}
	dec := json.NewDecoder(strings.NewReader(res.Body))
	dec.UseNumber()
	if err := dec.Decode(&body); err != nil || len(body.Components) != 1 {
		tb.t.Fatalf("livewiretest: the update of %s returned %s", tb.name, res.Body)
	}
	tb.status = res.Status
	tb.body = ""
	tb.cause = nil
	tb.effects = body.Components[0].Effects
	if markup, ok := tb.effects["html"].(string); ok {
		tb.html = markup
	}
	tb.setSnapshot(body.Components[0].Snapshot)

	return tb
}

// Set sets a property, or a dotted path inside one, as wire:model does.
func (tb *Testable) Set(name string, value any) *Testable {
	tb.t.Helper()

	return tb.update(map[string]any{name: value}, nil)
}

// SetMany sets several properties in one update.
func (tb *Testable) SetMany(values map[string]any) *Testable {
	tb.t.Helper()

	return tb.update(values, nil)
}

// Toggle flips a boolean property, as $toggle does.
func (tb *Testable) Toggle(name string) *Testable {
	tb.t.Helper()

	return tb.Call("$toggle", name)
}

// Call calls an action with params, as wire:click does.
func (tb *Testable) Call(method string, params ...any) *Testable {
	tb.t.Helper()
	if params == nil {
		params = []any{}
	}

	return tb.update(nil, []map[string]any{{"method": method, "params": params, "metadata": map[string]any{}}})
}

// Refresh renders the component again, as $refresh does.
func (tb *Testable) Refresh() *Testable {
	tb.t.Helper()

	return tb.Call("$refresh")
}

// Dispatch sends an event to the component's listener, as an event from
// another component does. Pass a single livewire.Params to send named
// parameters.
func (tb *Testable) Dispatch(event string, params ...any) *Testable {
	tb.t.Helper()
	var p any = params
	if len(params) == 1 {
		if named, ok := params[0].(livewire.Params); ok {
			p = map[string]any(named)
		}
	}
	if params == nil {
		p = []any{}
	}

	return tb.Call("__dispatch", event, p)
}

// Upload uploads files to a file property, as wire:model on a file input
// does: through the signed upload endpoint, then _finishUpload. More than
// one file uploads them as a multiple upload.
func (tb *Testable) Upload(name string, files ...webtest.File) *Testable {
	tb.t.Helper()
	tb.Call("_startUpload", name, []any{}, len(files) > 1)
	if tb.status != http.StatusOK {
		return tb
	}
	var signedURL string
	for _, d := range tb.dispatches() {
		if d["name"] == "upload:generatedSignedUrl" {
			params, _ := d["params"].(map[string]any)
			signedURL, _ = params["url"].(string)
		}
	}
	if signedURL == "" {
		tb.t.Fatalf("livewiretest: %s didn't answer _startUpload with a signed URL", tb.name)
	}
	for i := range files {
		files[i].Field = "files[]"
	}
	// The signature covers the URL's host, so post to the URL as signed.
	res := tb.client.Upload(signedURL, nil, files...)
	if res.Status == http.StatusUnprocessableEntity {
		return tb.Call("_uploadErrored", name, res.Body, len(files) > 1)
	}
	if res.Status != http.StatusOK {
		tb.fail(res)

		return tb
	}
	var body struct {
		Paths []string `json:"paths"`
	}
	if err := json.Unmarshal([]byte(res.Body), &body); err != nil {
		tb.t.Fatalf("livewiretest: the upload endpoint returned %s", res.Body)
	}

	return tb.Call("_finishUpload", name, body.Paths, len(files) > 1)
}

// ID returns the component's ID.
func (tb *Testable) ID() string {
	id, _ := tb.memo["id"].(string)

	return id
}

// HTML returns the component's latest HTML. Its snapshot and effects
// attributes are left out unless withSnapshot is true.
func (tb *Testable) HTML(withSnapshot ...bool) string {
	if len(withSnapshot) > 0 && withSnapshot[0] {
		return tb.html
	}

	return stripSnapshot(tb.html)
}

var snapshotAttrs = regexp.MustCompile(` wire:(snapshot|effects)="[^"]*"`)

func stripSnapshot(markup string) string {
	return snapshotAttrs.ReplaceAllString(markup, "")
}

// Get returns a property, or the value at a dotted path inside one, as the
// browser sees it: numbers as int64 or float64, lists as []any, and objects
// as map[string]any.
func (tb *Testable) Get(path string) any {
	v, _ := lookup(tb.data, path)

	return v
}

// Effects returns the effects of the latest request.
func (tb *Testable) Effects() map[string]any {
	return tb.effects
}

// Errors returns the component's validation errors by field.
func (tb *Testable) Errors() map[string][]string {
	out := map[string][]string{}
	errs, _ := tb.memo["errors"].(map[string]any)
	for field, list := range errs {
		for _, m := range list.([]any) {
			out[field] = append(out[field], fmt.Sprint(m))
		}
	}

	return out
}

func lookup(data map[string]any, path string) (any, bool) {
	var cur any = data
	for _, seg := range strings.Split(path, ".") {
		cur = untuple(cur)
		switch node := cur.(type) {
		case map[string]any:
			v, ok := node[seg]
			if !ok {
				return nil, false
			}
			cur = v
		case []any:
			i := -1
			fmt.Sscan(seg, &i)
			if i < 0 || i >= len(node) {
				return nil, false
			}
			cur = node[i]
		default:
			return nil, false
		}
	}

	return normalize(cur), true
}

func untuple(v any) any {
	if list, ok := v.([]any); ok && len(list) == 2 {
		if m, ok := list[1].(map[string]any); ok {
			if _, ok := m["s"]; ok {
				return list[0]
			}
		}
	}

	return v
}

// normalize strips tuples and turns json.Numbers into int64 or float64.
func normalize(v any) any {
	v = untuple(v)
	switch node := v.(type) {
	case []any:
		out := make([]any, len(node))
		for i, c := range node {
			out[i] = normalize(c)
		}

		return out
	case map[string]any:
		out := make(map[string]any, len(node))
		for k, c := range node {
			out[k] = normalize(c)
		}

		return out
	case json.Number:
		if n, err := node.Int64(); err == nil {
			return n
		}
		f, _ := node.Float64()

		return f
	}

	return v
}

// canonical returns v's JSON form, for comparing Go values with the
// browser's.
func canonical(v any) string {
	raw, err := json.Marshal(v)
	if err != nil {
		return fmt.Sprintf("%#v", v)
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var generic any
	if err := dec.Decode(&generic); err != nil {
		return string(raw)
	}
	out, _ := json.Marshal(normalize(generic))

	return string(out)
}

// check fails the test with an unexpected failed request, if there was one.
func (tb *Testable) check() bool {
	tb.t.Helper()
	if tb.unchecked {
		tb.unchecked = false
		tb.t.Errorf("livewiretest: the last request to %s failed with status %d: %v\n%s", tb.name, tb.status, tb.cause, tb.body)

		return false
	}

	return true
}

// AssertStatus asserts the latest request answered with status, such as 403
// from an action that aborted.
func (tb *Testable) AssertStatus(status int) *Testable {
	tb.t.Helper()
	tb.unchecked = false
	if tb.status != status {
		tb.t.Errorf("livewiretest: got status %d from %s, want %d\n%s", tb.status, tb.name, status, tb.body)
	}

	return tb
}

// AssertOK asserts the latest request succeeded.
func (tb *Testable) AssertOK() *Testable {
	tb.t.Helper()

	return tb.AssertStatus(http.StatusOK)
}

// AssertForbidden asserts the latest request answered 403.
func (tb *Testable) AssertForbidden() *Testable {
	tb.t.Helper()

	return tb.AssertStatus(http.StatusForbidden)
}

// AssertUnauthorized asserts the latest request answered 401.
func (tb *Testable) AssertUnauthorized() *Testable {
	tb.t.Helper()

	return tb.AssertStatus(http.StatusUnauthorized)
}

// AssertNotFound asserts the latest request answered 404.
func (tb *Testable) AssertNotFound() *Testable {
	tb.t.Helper()

	return tb.AssertStatus(http.StatusNotFound)
}

func (tb *Testable) sees(text string, escape bool) bool {
	markup := stripSnapshot(tb.html)
	if strings.Contains(markup, text) {
		return true
	}

	return escape && strings.Contains(markup, html.EscapeString(text))
}

// AssertSee asserts the HTML contains each text, escaped or not.
func (tb *Testable) AssertSee(texts ...string) *Testable {
	tb.t.Helper()
	if !tb.check() {
		return tb
	}
	for _, text := range texts {
		if !tb.sees(text, true) {
			tb.t.Errorf("livewiretest: %s doesn't show %q in:\n%s", tb.name, text, stripSnapshot(tb.html))
		}
	}

	return tb
}

// AssertDontSee asserts the HTML contains none of texts.
func (tb *Testable) AssertDontSee(texts ...string) *Testable {
	tb.t.Helper()
	if !tb.check() {
		return tb
	}
	for _, text := range texts {
		if tb.sees(text, true) {
			tb.t.Errorf("livewiretest: %s shows %q in:\n%s", tb.name, text, stripSnapshot(tb.html))
		}
	}

	return tb
}

// AssertSeeHTML asserts the HTML contains each markup fragment as written.
func (tb *Testable) AssertSeeHTML(fragments ...string) *Testable {
	tb.t.Helper()
	if !tb.check() {
		return tb
	}
	for _, f := range fragments {
		if !tb.sees(f, false) {
			tb.t.Errorf("livewiretest: %s doesn't contain the markup %q in:\n%s", tb.name, f, stripSnapshot(tb.html))
		}
	}

	return tb
}

// AssertDontSeeHTML asserts the HTML contains none of the markup fragments.
func (tb *Testable) AssertDontSeeHTML(fragments ...string) *Testable {
	tb.t.Helper()
	if !tb.check() {
		return tb
	}
	for _, f := range fragments {
		if tb.sees(f, false) {
			tb.t.Errorf("livewiretest: %s contains the markup %q", tb.name, f)
		}
	}

	return tb
}

// AssertSeeInOrder asserts the HTML contains texts in order.
func (tb *Testable) AssertSeeInOrder(texts ...string) *Testable {
	tb.t.Helper()
	if !tb.check() {
		return tb
	}
	markup := stripSnapshot(tb.html)
	at := 0
	for _, text := range texts {
		i := strings.Index(markup[at:], text)
		if i < 0 {
			i = strings.Index(markup[at:], html.EscapeString(text))
		}
		if i < 0 {
			tb.t.Errorf("livewiretest: %s doesn't show %q after the texts before it in:\n%s", tb.name, text, markup)

			return tb
		}
		at += i + len(text)
	}

	return tb
}

// AssertSet asserts a property, or a dotted path inside one, has value. Go
// values compare by their JSON form, so int 2 matches the browser's 2.
func (tb *Testable) AssertSet(path string, value any) *Testable {
	tb.t.Helper()
	if !tb.check() {
		return tb
	}
	got, ok := lookup(tb.data, path)
	if !ok {
		tb.t.Errorf("livewiretest: %s has no property %q", tb.name, path)

		return tb
	}
	if canonical(got) != canonical(value) {
		tb.t.Errorf("livewiretest: %s.%s is %s, want %s", tb.name, path, canonical(got), canonical(value))
	}

	return tb
}

// AssertNotSet asserts a property doesn't have value.
func (tb *Testable) AssertNotSet(path string, value any) *Testable {
	tb.t.Helper()
	if !tb.check() {
		return tb
	}
	if got, ok := lookup(tb.data, path); ok && canonical(got) == canonical(value) {
		tb.t.Errorf("livewiretest: %s.%s is %s", tb.name, path, canonical(got))
	}

	return tb
}

// AssertSetStrict asserts a property has value, comparing as reflect.DeepEqual
// on the browser's form of both.
func (tb *Testable) AssertSetStrict(path string, value any) *Testable {
	tb.t.Helper()
	got, _ := lookup(tb.data, path)
	want := normalize(decode(canonical(value)))
	if !reflect.DeepEqual(got, want) {
		tb.t.Errorf("livewiretest: %s.%s is %#v, want %#v", tb.name, path, got, want)
	}

	return tb
}

func decode(raw string) any {
	dec := json.NewDecoder(strings.NewReader(raw))
	dec.UseNumber()
	var v any
	_ = dec.Decode(&v)

	return v
}

// AssertCount asserts a list or map property has count items.
func (tb *Testable) AssertCount(path string, count int) *Testable {
	tb.t.Helper()
	if !tb.check() {
		return tb
	}
	got, _ := lookup(tb.data, path)
	n := -1
	switch v := got.(type) {
	case []any:
		n = len(v)
	case map[string]any:
		n = len(v)
	}
	if n != count {
		tb.t.Errorf("livewiretest: %s.%s has %d items, want %d", tb.name, path, n, count)
	}

	return tb
}

func (tb *Testable) dispatches() []map[string]any {
	list, _ := tb.effects["dispatches"].([]any)
	out := make([]map[string]any, 0, len(list))
	for _, d := range list {
		if m, ok := d.(map[string]any); ok {
			out = append(out, normalize(m).(map[string]any))
		}
	}

	return out
}

// dispatchMatches reports whether a dispatched event has the params a test
// expects: a single livewire.Params matches named parameters it includes,
// and other values match positional parameters in order.
func dispatchMatches(d map[string]any, params []any) bool {
	if len(params) == 0 {
		return true
	}
	if len(params) == 1 {
		if named, ok := params[0].(livewire.Params); ok {
			got, _ := d["params"].(map[string]any)
			for k, v := range named {
				if canonical(got[k]) != canonical(v) {
					return false
				}
			}

			return true
		}
	}
	got, _ := d["params"].([]any)
	if len(got) < len(params) {
		return false
	}
	for i, v := range params {
		if canonical(got[i]) != canonical(v) {
			return false
		}
	}

	return true
}

// AssertDispatched asserts the latest request dispatched event, with params
// if given.
func (tb *Testable) AssertDispatched(event string, params ...any) *Testable {
	tb.t.Helper()
	if !tb.check() {
		return tb
	}
	var names []string
	for _, d := range tb.dispatches() {
		names = append(names, fmt.Sprint(d["name"]))
		if d["name"] == event && dispatchMatches(d, params) {
			return tb
		}
	}
	tb.t.Errorf("livewiretest: %s didn't dispatch %q with %v; it dispatched %v", tb.name, event, params, names)

	return tb
}

// AssertDispatchedTo asserts the latest request dispatched event to the
// component registered as component.
func (tb *Testable) AssertDispatchedTo(component, event string) *Testable {
	tb.t.Helper()
	if !tb.check() {
		return tb
	}
	for _, d := range tb.dispatches() {
		if d["name"] == event && d["component"] == component {
			return tb
		}
	}
	tb.t.Errorf("livewiretest: %s didn't dispatch %q to %s", tb.name, event, component)

	return tb
}

// AssertNotDispatched asserts the latest request didn't dispatch event.
func (tb *Testable) AssertNotDispatched(event string) *Testable {
	tb.t.Helper()
	if !tb.check() {
		return tb
	}
	for _, d := range tb.dispatches() {
		if d["name"] == event {
			tb.t.Errorf("livewiretest: %s dispatched %q", tb.name, event)
		}
	}

	return tb
}

// AssertRedirect asserts the latest request redirects the browser, to url if
// given.
func (tb *Testable) AssertRedirect(url ...string) *Testable {
	tb.t.Helper()
	if !tb.check() {
		return tb
	}
	got, ok := tb.effects["redirect"].(string)
	if !ok {
		tb.t.Errorf("livewiretest: %s didn't redirect", tb.name)

		return tb
	}
	if len(url) > 0 && got != url[0] && !strings.HasSuffix(got, url[0]) {
		tb.t.Errorf("livewiretest: %s redirected to %q, want %q", tb.name, got, url[0])
	}

	return tb
}

// AssertRedirectToRoute asserts the latest request redirects to a named
// route.
func (tb *Testable) AssertRedirectToRoute(name string, params ...any) *Testable {
	tb.t.Helper()

	return tb.AssertRedirect(tb.client.Route(name, params...))
}

// AssertNoRedirect asserts the latest request doesn't redirect.
func (tb *Testable) AssertNoRedirect() *Testable {
	tb.t.Helper()
	if !tb.check() {
		return tb
	}
	if got, ok := tb.effects["redirect"].(string); ok {
		tb.t.Errorf("livewiretest: %s redirected to %q", tb.name, got)
	}

	return tb
}

// AssertHasErrors asserts the component has validation errors: on each of
// fields, or on any field when none are given.
func (tb *Testable) AssertHasErrors(fields ...string) *Testable {
	tb.t.Helper()
	if !tb.check() {
		return tb
	}
	errs := tb.Errors()
	if len(fields) == 0 && len(errs) == 0 {
		tb.t.Errorf("livewiretest: %s has no validation errors", tb.name)
	}
	for _, f := range fields {
		if len(errs[f]) == 0 {
			tb.t.Errorf("livewiretest: %s has no validation error for %q; it has %v", tb.name, f, errs)
		}
	}

	return tb
}

// AssertHasErrorMessage asserts field has the validation error message.
func (tb *Testable) AssertHasErrorMessage(field, message string) *Testable {
	tb.t.Helper()
	if !tb.check() {
		return tb
	}
	if !slices.Contains(tb.Errors()[field], message) {
		tb.t.Errorf("livewiretest: %s has no error %q for %q; it has %v", tb.name, message, field, tb.Errors()[field])
	}

	return tb
}

// AssertHasNoErrors asserts the component has no validation errors: on each
// of fields, or on any field when none are given.
func (tb *Testable) AssertHasNoErrors(fields ...string) *Testable {
	tb.t.Helper()
	if !tb.check() {
		return tb
	}
	errs := tb.Errors()
	if len(fields) == 0 && len(errs) > 0 {
		tb.t.Errorf("livewiretest: %s has validation errors: %v", tb.name, errs)
	}
	for _, f := range fields {
		if len(errs[f]) > 0 {
			tb.t.Errorf("livewiretest: %s has validation errors for %q: %v", tb.name, f, errs[f])
		}
	}

	return tb
}

// AssertReturned asserts the latest action returned value.
func (tb *Testable) AssertReturned(value any) *Testable {
	tb.t.Helper()
	if !tb.check() {
		return tb
	}
	returns, _ := tb.effects["returns"].([]any)
	if len(returns) == 0 {
		tb.t.Errorf("livewiretest: %s returned nothing", tb.name)

		return tb
	}
	if got := normalize(returns[len(returns)-1]); canonical(got) != canonical(value) {
		tb.t.Errorf("livewiretest: %s returned %s, want %s", tb.name, canonical(got), canonical(value))
	}

	return tb
}

// AssertJs asserts the latest request evaluates the JavaScript expression in
// the browser.
func (tb *Testable) AssertJs(expression string) *Testable {
	tb.t.Helper()
	if !tb.check() {
		return tb
	}
	list, _ := tb.effects["xjs"].([]any)
	for _, item := range list {
		if m, ok := item.(map[string]any); ok && m["expression"] == expression {
			return tb
		}
	}
	tb.t.Errorf("livewiretest: %s didn't evaluate %q", tb.name, expression)

	return tb
}
