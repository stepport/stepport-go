package redis

import (
	"errors"
	"strings"
	"unicode/utf8"

	"github.com/gomodule/redigo/redis"
	"github.com/stepport/stepport-go/internal/fixture"
)

type sample struct {
	data        []byte
	expiry, now int64
}

// GETRANGE returns an empty string for both an absent key and empty text.
// Only a complete, consistent PEXPIRETIME and TIME can disambiguate them.
func decode(reply any, limit int) (sample, error) {
	parts, ok := reply.([]any)
	if !ok || len(parts) != 3 {
		return sample{}, errors.New("unavailable")
	}
	expiry, validExpiry := parts[1].(int64)
	now, validTime := milliseconds(parts[2])
	data, validData := parts[0].([]byte)
	serverErr, _ := parts[0].(redis.Error)
	switch {
	case !validTime || now <= 0 || !validExpiry || expiry < -2 || expiry == 0:
		return sample{}, errors.New("unavailable")
	case expiry != -2 && strings.HasPrefix(string(serverErr), "WRONGTYPE "):
		return sample{}, errors.New("wrongType")
	case !validData || data == nil || (expiry == -2 && len(data) != 0):
		return sample{}, errors.New("unavailable")
	case len(data) > limit:
		return sample{}, errors.New("tooLarge")
	case expiry > 0 && expiry <= now:
		return sample{}, errors.New("expired")
	}
	return sample{data, expiry, now}, nil
}

func (s sample) value(format Format) (any, error) {
	if format == JSON {
		value, err := fixture.Decode(s.data)
		if err != nil {
			return nil, errors.New("invalidJSON")
		}
		return value, nil
	}
	if !utf8.Valid(s.data) {
		return nil, errors.New("invalidText")
	}
	return string(s.data), nil
}

// Only ordinary differences in a complete, valid sample can be pending.
type difference string

func (d difference) Error() string { return string(d) }

func (goal requirement) evaluate(d Record, next *baseline, s sample) (any, error) {
	if err := next.check(d, s, goal); err != nil || s.expiry == -2 {
		return nil, err
	}
	value, err := s.value(d.Format)
	if err != nil {
		return nil, err
	}
	if goal.absent {
		return nil, difference("present")
	}
	if goal.match != nil {
		match, err := goal.match(value)
		if err != nil {
			return nil, errors.New("comparison failed")
		}
		if !match {
			return nil, difference("mismatch")
		}
	}
	return value, nil
}

// The caller commits this copy only after comparison and cleanup succeed.
// A later absence can narrow the creation window, never erase a deadline.
type baseline struct {
	last, expiry int64
}

func (b *baseline) check(d Record, s sample, goal requirement) error {
	before := max(b.last, d.BeforeCreate.UnixMilli())
	switch {
	case s.now < before:
		return errors.New("clockReversed")
	case goal.absent && s.expiry == -2:
		b.last = s.now
		return nil
	case goal.absent && goal.within == "":
		return difference("present")
	case s.expiry == -2:
		return difference("missing")
	case d.TTL == 0 && s.expiry != -1:
		return errors.New("expiring")
	case d.TTL > 0 && s.expiry == -1:
		return errors.New("persistent")
	case b.expiry != 0 && b.expiry != s.expiry:
		return errors.New("changedExpiry")
	case d.TTL > 0 && before == 0 && !goal.absent:
		return errors.New("missing creation time")
	case d.TTL > 0 && b.expiry == 0:
		// Waiting for absence need not establish a creation time, but
		// an invalid lifetime must never become a pending difference.
		// Subtraction avoids overflow near the end of the timestamp range.
		if before > 0 && s.expiry-before < d.TTL.Milliseconds() || s.expiry-s.now > d.TTL.Milliseconds() {
			return errors.New("invalidTTL")
		}
	}
	b.last, b.expiry = s.now, s.expiry
	return nil
}
