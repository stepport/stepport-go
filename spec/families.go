// Package spec provides the portable step family map to installed tools.
package spec

import _ "embed"

//go:embed step-families.json
var stepFamilies string

// StepFamilies returns the JSON task map in guide order.
func StepFamilies() string { return stepFamilies }
