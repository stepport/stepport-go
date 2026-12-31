package s3match

import (
	"errors"
	"time"
)

// ParseTimeout is shared by the registered step and both offline check modes.
func ParseTimeout(raw string) (time.Duration, error) {
	d, err := time.ParseDuration(raw)
	if err != nil || d <= 0 || d > 3*time.Second {
		return 0, errors.New("expected a positive S3 wait duration of at most 3s")
	}
	return d, nil
}
