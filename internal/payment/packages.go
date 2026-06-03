// internal/payment/packages.go
//
// Credit package definitions — single source of truth used by BOTH
// Stripe and NexaPay. Add or change packages here and both gateways
// automatically pick up the changes.

package payment

import (
	"errors"
	"fmt"
)

// CreditPackage defines a purchasable credits bundle.
type CreditPackage struct {
	ID        string  // unique identifier, e.g. "pack_10"
	Credits   int     // number of posting credits granted
	AmountUSD float64 // price in US dollars
	Label     string  // display label
	Featured  bool    // show as recommended/highlighted in UI
}

// Packages is the master list of available credit packages.
// Matches the existing Stripe credit packs: 10 credits for €10, 100 for €100, 500 for €450.
var Packages = []CreditPackage{
	{
		ID:        "pack_10",
		Credits:   10,
		AmountUSD: 10.00,
		Label:     "10 Kredite — $10",
		Featured:  false,
	},
	{
		ID:        "pack_100",
		Credits:   100,
		AmountUSD: 100.00,
		Label:     "100 Kredite — $100",
		Featured:  true, // most popular
	},
	{
		ID:        "pack_500",
		Credits:   500,
		AmountUSD: 450.00,
		Label:     "500 Kredite — $450 (kurseni 10%)",
		Featured:  false,
	},
}

// GetPackage returns a CreditPackage by ID.
// Returns an error if the package ID is not found.
func GetPackage(id string) (CreditPackage, error) {
	for _, p := range Packages {
		if p.ID == id {
			return p, nil
		}
	}
	return CreditPackage{}, fmt.Errorf("credit package %q not found", id)
}

// ErrPackageNotFound is returned when a package ID doesn't match any known package.
var ErrPackageNotFound = errors.New("credit package not found")
