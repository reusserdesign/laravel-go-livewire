package livewire_test

import (
	"testing"

	"go.laravel.com/laraveltest"
	"go.laravel.com/webtest"

	livewire "github.com/reusserdesign/laravel-go-livewire"
	"github.com/reusserdesign/laravel-go-livewire/livewiretest"
)

// EditProfile takes files in nested structs.
type EditProfile struct {
	livewire.Component
	Form struct {
		Avatar  *livewire.TemporaryUpload   `json:"avatar"`
		Gallery []*livewire.TemporaryUpload `json:"gallery"`
	} `json:"form"`
}

func (c *EditProfile) Template() string {
	return `<div>{{with .Form.Avatar}}{{.Name}}{{end}}{{range .Form.Gallery}}{{.Name}}{{end}}</div>`
}

func TestUploadsInNestedStructsCanBeRead(t *testing.T) {
	client := newAppWith(t, livewire.Define[EditProfile]("edit-profile"), laraveltest.FakeDisk())
	livewiretest.Test(t, client, "edit-profile").
		Upload("form.avatar", webtest.File{Name: "me.png", Content: tinyPNG(t)}).
		AssertSee("me.png").
		Upload("form.gallery", webtest.File{Name: "a.png", Content: tinyPNG(t)}).
		Refresh().
		AssertSee("me.png", "a.png")
}
