// Package badge stands in for a library that knows nothing of goracle. It has
// the two kinds of type that a generator cannot fill in by itself: an ID whose
// bytes are not all valid, as in a UUID, and an Expiry that hides its fields,
// as time.Time does.
package badge

import (
	"encoding/hex"
	"errors"
	"fmt"
)

// ID is three bytes and the sum of them.
type ID [4]byte

// NewID returns the ID of three bytes.
func NewID(a, b, c byte) ID { return ID{a, b, c, a + b + c} }

// ParseID reads what String writes.
func ParseID(s string) (id ID, err error) {
	b, err := hex.DecodeString(s)
	if err != nil {
		return ID{}, err
	}
	if len(b) != len(id) || ID(b) != NewID(b[0], b[1], b[2]) {
		return ID{}, errors.New("badge: " + s + " is not an ID")
	}
	return ID(b), nil
}

func (id ID) String() string { return hex.EncodeToString(id[:]) }

// MarshalText writes id as String does.
func (id ID) MarshalText() ([]byte, error) { return []byte(id.String()), nil }

// UnmarshalText reads it as ParseID does.
func (id *ID) UnmarshalText(text []byte) (err error) {
	*id, err = ParseID(string(text))
	return err
}

// Expiry is the last month in which a badge works.
type Expiry struct{ year, month int }

// NewExpiry returns an error when month is not one of 1 to 12.
func NewExpiry(year, month int) (Expiry, error) {
	if month < 1 || month > 12 {
		return Expiry{}, fmt.Errorf("badge: %d is not a month", month)
	}
	return Expiry{year, month}, nil
}

// Year returns the year.
func (e Expiry) Year() int { return e.year }

// Month returns the month, from 1 to 12.
func (e Expiry) Month() int { return e.month }

// MarshalText writes e as 2024-05.
func (e Expiry) MarshalText() ([]byte, error) {
	return fmt.Appendf(nil, "%04d-%02d", e.year, e.month), nil
}

// UnmarshalText reads what MarshalText writes.
func (e *Expiry) UnmarshalText(text []byte) error {
	var year, month int
	if _, err := fmt.Sscanf(string(text), "%d-%d", &year, &month); err != nil {
		return err
	}
	read, err := NewExpiry(year, month)
	*e = read
	return err
}
