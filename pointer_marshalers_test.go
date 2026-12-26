package livewire_test

import (
	"math/big"
	"testing"

	livewire "github.com/reusserdesign/laravel-go-livewire"
	"github.com/reusserdesign/laravel-go-livewire/livewiretest"
)

// Ledger holds a type whose MarshalJSON has a pointer receiver.
type Ledger struct {
	livewire.Component
	Balance big.Int `json:"balance"`
}

func (c *Ledger) Deposit(n int64) { c.Balance.Add(&c.Balance, big.NewInt(n)) }

func (c *Ledger) Template() string { return `<div>Balance: {{.Balance.String}}</div>` }

func TestMarshalersWithPointerReceiversSurviveTheSnapshot(t *testing.T) {
	client := newAppWith(t, livewire.Define[Ledger]("ledger"))
	livewiretest.Test(t, client, "ledger").
		AssertSee("Balance: 0").
		Call("deposit", 40).
		Call("deposit", 2).
		AssertSee("Balance: 42")
}
