package livewire

import (
	"encoding/json"
	"net/http"

	"go.laravel.com/config"
	"go.laravel.com/routing"
	"go.laravel.com/web"
)

// routes adds the endpoints that need the web group's session and CSRF
// protection.
func (lw *Livewire) routes(route *routing.Router, _ *config.Config) {
	route.Post(lw.config.Prefix+"/update", lw.handleUpdate).Name("livewire.update")
	uploads := int64(lw.config.Uploads.MaxSize)*1024*10 + 1<<20
	route.Limits(web.Limits{Uploads: uploads}).
		Post(lw.config.Prefix+"/upload-file", lw.handleUpload).Name("livewire.upload-file")
	route.Get(lw.config.Prefix+"/preview-file/{filename}", lw.handlePreview).Name("livewire.preview-file")
	if lw.testing {
		route.Post(lw.config.Prefix+"/testing/mount", lw.handleTestMount).Name("livewire.testing.mount")
	}
}

// updateRequest is the body livewire.js posts to the update endpoint.
type updateRequest struct {
	Components []componentPayload `json:"components"`
}

// handleUpdate answers the update endpoint: it updates each component the
// browser sent and returns their new snapshots and effects, as
// HandleRequests::handleUpdate does.
func (lw *Livewire) handleUpdate(r *web.Request) *web.Response {
	// livewire.js always sends both; their absence means a scanner, which
	// gets no confirmation that the endpoint exists.
	if r.Header.Get("X-Livewire") == "" || !r.IsJSON() {
		return web.Abort(http.StatusNotFound)
	}
	if max := lw.config.Payload.MaxSize; max > 0 && r.ContentLength > int64(max) {
		return web.Fail(&PayloadError{Limit: "payload size", Actual: int(r.ContentLength), Max: max, status: http.StatusRequestEntityTooLarge})
	}
	var payload updateRequest
	if err := r.JSONInto(&payload); err != nil || len(payload.Components) == 0 {
		return web.Abort(http.StatusNotFound)
	}
	for _, c := range payload.Components {
		if c.Snapshot == "" {
			return web.Abort(http.StatusNotFound)
		}
	}
	if max := lw.config.Payload.MaxComponents; max > 0 && len(payload.Components) > max {
		return web.Fail(&PayloadError{Limit: "number of components", Actual: len(payload.Components), Max: max})
	}

	responses := make([]any, 0, len(payload.Components))
	for _, p := range payload.Components {
		res, _, err := lw.update(r, p)
		if err != nil {
			return web.Fail(err)
		}
		responses = append(responses, res)
	}

	return web.JSON(map[string]any{"components": responses, "assets": []any{}})
}

// handleTestMount mounts a component for livewiretest, in the testing
// environment only, and returns what the browser would receive.
func (lw *Livewire) handleTestMount(r *web.Request) *web.Response {
	var body struct {
		Name   string         `json:"name"`
		Params map[string]any `json:"params"`
	}
	if err := r.JSONInto(&body); err != nil {
		return web.Fail(err)
	}
	m, err := lw.mount(r, body.Name, Params(stripParams(body.Params)), "", nil)
	if err != nil {
		return web.Fail(err)
	}
	encoded, err := m.Snapshot.encode()
	if err != nil {
		return web.Fail(err)
	}
	res := web.JSON(map[string]any{
		"html":     m.HTML,
		"snapshot": json.RawMessage(encoded),
		"effects":  m.Effects,
	})

	return res
}

// stripParams converts JSON numbers in params to Go numbers.
func stripParams(params map[string]any) map[string]any {
	out := make(map[string]any, len(params))
	for k, v := range params {
		out[k] = v
	}

	return out
}
