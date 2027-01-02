package cataloguetest

import (
	"fmt"
	"regexp"
	"strings"

	"github.com/cucumber/godog"
)

var paymentID = regexp.MustCompile(`^@P(0[1-9]|[1-9][0-9]+)$`)

// PaymentTag reads the complete tag used by the HTTP inventory and snippet
// examples. Generated editor examples can have no payment ID.
func PaymentTag(scenario *godog.Scenario) (string, error) {
	var id string
	for _, tag := range scenario.Tags {
		// Other tags such as @Priority do not identify a payment.
		digits, ok := strings.CutPrefix(tag.Name, "@P")
		if !ok || digits == "" || digits[0] < '0' || digits[0] > '9' {
			continue
		}
		if id != "" {
			return "", fmt.Errorf("%q has multiple payment IDs", scenario.Name)
		}
		id = tag.Name
	}
	if id != "" && !paymentID.MatchString(id) {
		return "", fmt.Errorf("%q has invalid payment ID %q", scenario.Name, id)
	}
	return id, nil
}
