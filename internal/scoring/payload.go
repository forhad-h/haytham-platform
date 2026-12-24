package scoring

import (
	"encoding/json"

	"github.com/forhad-h/haytham-platform/internal/telemetry"
)

// cleanedUp reports whether an atomic_run event recorded that its cleanup ran.
func cleanedUp(e telemetry.Event) bool {
	var p struct {
		CleanedUp bool `json:"cleaned_up"`
	}
	if err := json.Unmarshal(e.Payload, &p); err != nil {
		return false
	}
	return p.CleanedUp
}
