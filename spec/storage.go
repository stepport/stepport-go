package spec

import _ "embed"

// The installed CLI reads only the portable grammar and matching cases.
// These contracts contain synthetic data and need no reader configuration.

//go:embed redis.json
var redisContract string

//go:embed postgresql.json
var postgresContract string

// StorageCatalogue returns the portable JSON contract for an optional
// extension, or the empty string for an unknown name.
func StorageCatalogue(name string) string {
	switch name {
	case "redis":
		return redisContract
	case "postgresql":
		return postgresContract
	}
	return ""
}
