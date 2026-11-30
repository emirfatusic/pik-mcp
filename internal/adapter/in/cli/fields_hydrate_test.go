package cli

import "testing"

// The CLI hydrates without a cap, so fields it never hydrated for before must
// not start triggering a detail fetch per result.
func TestCLIFieldsNeedDetailsUnchanged(t *testing.T) {
	for _, f := range []string{"created_at", "power_kw", "transmission", "body", "engine_cc"} {
		if fieldsNeedDetails([]string{"id", f}) {
			t.Errorf("%s must not trigger uncapped CLI hydration", f)
		}
	}
	if !fieldsNeedDetails([]string{"attributes.gorivo"}) {
		t.Error("existing detail fields must still hydrate")
	}
}
