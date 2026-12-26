package livewire_test

import (
	"context"
	"testing"

	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	livewire "github.com/reusserdesign/laravel-go-livewire"
	"github.com/reusserdesign/laravel-go-livewire/livewiretest"
)

// Checkout's actions return responses.
type Checkout struct {
	livewire.Component
	Email string `json:"email"`
}

func (c *Checkout) Rules() validation.Rules {
	return validation.For(c, rule.Field(&c.Email, rule.Required))
}

func (c *Checkout) Pay(ctx context.Context) (*web.Response, error) {
	if err := c.Validate(ctx); err != nil {
		return nil, err
	}

	return web.Redirect("/thanks"), nil
}

func (c *Checkout) Stay() *web.Response { return nil }

func (c *Checkout) Template() string {
	return `<form>{{with error "email"}}<p>{{.}}</p>{{end}}</form>`
}

func TestActionsMayReturnANilResponse(t *testing.T) {
	client := newAppWith(t, livewire.Define[Checkout]("checkout"))
	livewiretest.Test(t, client, "checkout").
		Call("pay").
		AssertHasErrors("email").
		AssertNoRedirect().
		Call("stay").
		AssertOK().
		AssertNoRedirect().
		Set("email", "taylor@example.com").
		Call("pay").
		AssertRedirect("/thanks")
}
