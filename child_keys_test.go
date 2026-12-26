package livewire_test

import (
	"regexp"
	"testing"

	livewire "github.com/reusserdesign/laravel-go-livewire"
	"github.com/reusserdesign/laravel-go-livewire/livewiretest"
)

// Page shows a counter above a dashboard once it's open.
type Page struct {
	livewire.Component
	Open bool `json:"open"`
}

func (c *Page) Template() string {
	return `<div>{{if .Open}}{{livewire "counter" "count" 5}}{{end}}{{livewire "dashboard"}}</div>`
}

func TestAChildThatAppearsDoesNotTakeAnotherChildsPlace(t *testing.T) {
	client := newAppWith(t, livewire.Define[Page]("page"))
	dashboard := regexp.MustCompile(`<ul[^>]* wire:id="([^"]+)" wire:name="dashboard"`)

	test := livewiretest.Test(t, client, "page")
	before := dashboard.FindStringSubmatch(test.HTML())
	if before == nil {
		t.Fatalf("no dashboard in:\n%s", test.HTML())
	}

	test.Set("open", true).AssertSee("Count: 5")
	stub := `<ul wire:id="` + before[1] + `" wire:name="dashboard"`
	test.AssertSeeHTML(stub)

	test.Set("open", false).AssertDontSee("Count: 5").AssertSeeHTML(stub)
}
