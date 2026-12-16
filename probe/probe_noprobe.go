//go:build goracle_noprobe

package probe

import "context"

// Report does nothing in a build with -tags goracle_noprobe.
func Report(ctx context.Context, name string, entered bool) {}
