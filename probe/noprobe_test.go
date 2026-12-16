//go:build goracle_noprobe

package probe_test

import (
	"context"
	"testing"

	"github.com/chrisprijic/goracle/internal/probehook"
	"github.com/chrisprijic/goracle/probe"
)

func TestReportIsEmptyUnderTheTag(t *testing.T) {
	ctx := probehook.With(context.Background(), func(string, bool) {
		t.Error("the hook ran in a goracle_noprobe build")
	})
	probe.Report(ctx, "search#found", true)
}
