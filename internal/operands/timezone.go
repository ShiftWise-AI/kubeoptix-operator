package operands

import (
	"fmt"
	"time"
	_ "time/tzdata"
)

// ValidateTimeZone verifies that a configured value can be resolved from the embedded IANA database.
func ValidateTimeZone(name string) error {
	if name == "Local" {
		return fmt.Errorf("invalid spec.timeZone %q: Local is a runtime-specific location, not an IANA time zone", name)
	}
	if _, err := time.LoadLocation(name); err != nil {
		return fmt.Errorf("invalid spec.timeZone %q: must be an IANA time zone name: %w", name, err)
	}
	return nil
}
