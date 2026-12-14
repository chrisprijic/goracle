// Package queryids illustrates an API that promises a stable JSON array.
package queryids

import (
	"encoding/json"
	"slices"
)

// Encode returns all IDs in ascending order, including duplicates.
// Missing IDs encode as [] and input order has no effect on the result.
func Encode(ids []string) ([]byte, error) {
	sorted := append([]string{}, ids...)
	slices.Sort(sorted)
	return json.Marshal(sorted)
}
