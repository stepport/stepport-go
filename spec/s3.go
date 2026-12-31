package spec

import _ "embed"

//go:embed s3.json
var s3Contract string

// S3Catalogue returns the portable grammar for immediate and bounded S3 checks.
func S3Catalogue() string { return s3Contract }
