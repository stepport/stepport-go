package spec

import _ "embed"

// The installed CLI reads only the portable grammar and matching cases.
// These contracts contain synthetic data and need no reader configuration.

//go:embed redis.json
var redisContract string

//go:embed postgresql.json
var postgresContract string

// StorageCatalogue returns the portable JSON contract for "redis" or
// "postgresql". Other names, including non-storage extensions, return "".
func StorageCatalogue(name string) string {
	switch name {
	case "redis":
		return redisContract
	case "postgresql":
		return postgresContract
	}
	return ""
}
