// Package search locates the first occurrence of a value in a sorted slice.
package search

import (
	"context"

	"github.com/chrisprijic/goracle/probe"
)

// Find returns the first index containing x, or -1 if the sorted slice lacks x.
func Find(ctx context.Context, values []int, x int) int {
	low, high := 0, len(values)
	for low < high {
		mid := low + (high-low)/2
		if values[mid] < x {
			low = mid + 1
		} else {
			high = mid
		}
	}
	present := low < len(values) && values[low] == x
	probe.Report(ctx, "search#found", present)
	if present {
		return low
	}
	return -1
}
