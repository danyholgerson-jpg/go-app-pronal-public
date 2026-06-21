// internal/payment/template_data.go
//
// Helper that builds the template data map for the Credits/Balance page.

package payment

import "os"

// CreditsPageData returns additional template data for the Buy Credits / Balance page.
// Merge this into your handler's data map.
//
// Usage in handler:
//
//	func (h *DashboardHandler) BalancePage(w http.ResponseWriter, r *http.Request) {
//	    data := map[string]interface{}{...}
//	    pd := payment.CreditsPageData()
//	    for k, v := range pd {
//	        data[k] = v
//	    }
//	    h.renderTemplate(...)
//	}
func CreditsPageData() map[string]any {
	return map[string]any{
		// Credit packages — same list used by both gateways
		"Packages": Packages,

		// Gateway visibility flags — read from .env at runtime
		// PayRam is the default gateway
		"PayRamEnabled":  os.Getenv("PAYRAM_ENABLED") == "true",
		// STRIPE HIDDEN — re-enable by setting STRIPE_ENABLED=true in .env
		"StripeEnabled":  os.Getenv("STRIPE_ENABLED") == "true",
		"NexaPayEnabled": os.Getenv("NEXAPAY_ENABLED") == "true",
	}
}
