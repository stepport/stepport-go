package spec

import _ "embed"

//go:embed s3.json
var s3Contract string

// S3Catalogue returns the portable grammar for S3 checks and verified field capture.
func S3Catalogue() string { return s3Contract }
