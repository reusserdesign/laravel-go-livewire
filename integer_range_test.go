package livewire_test

import (
	"testing"

	livewire "github.com/reusserdesign/laravel-go-livewire"
	"github.com/reusserdesign/laravel-go-livewire/livewiretest"
)

// Stock holds the integers an int64 and a float64 can't both hold.
type Stock struct {
	livewire.Component
	Quantity int    `json:"quantity"`
	Hash     uint64 `json:"hash"`
}

func (c *Stock) Fill() { c.Hash = 1<<64 - 1 }

func (c *Stock) Template() string { return `<div>{{.Quantity}} {{.Hash}}</div>` }

func TestIntegersOutOfRangeAreRejected(t *testing.T) {
	client := newAppWith(t, livewire.Define[Stock]("stock"))
	for _, value := range []any{"99999999999999999999", "1e30", 1e30, "-1e30", 9223372036854775808.0} {
		livewiretest.Test(t, client, "stock").
			Set("quantity", value).
			AssertStatus(500).
			AssertSet("quantity", 0)
	}
	livewiretest.Test(t, client, "stock").Set("quantity", "1e3").AssertSet("quantity", 1000)
}

func TestLargeUnsignedIntegersSurviveTheSnapshot(t *testing.T) {
	client := newAppWith(t, livewire.Define[Stock]("stock"))
	livewiretest.Test(t, client, "stock").
		Call("fill").
		Refresh().
		AssertSee("18446744073709551615").
		Set("hash", "9223372036854775808").
		AssertSee("9223372036854775808").
		Set("hash", -1).
		AssertStatus(500)
}
