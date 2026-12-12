package contract

import (
	"context"
	"slices"
)

type baseSelectionKey struct{}

// WithBaseSelection narrows knowledge tool access to the specified bases.
// Nested selections intersect, and an explicit empty selection permits no bases.
func WithBaseSelection(ctx context.Context, ids []uint64) context.Context {
	prior, restricted := ctx.Value(baseSelectionKey{}).([]uint64)
	selected := make([]uint64, 0, len(ids))
	seen := make(map[uint64]bool, len(ids))
	for _, id := range ids {
		if id != 0 && !seen[id] && (!restricted || slices.Contains(prior, id)) {
			selected = append(selected, id)
			seen[id] = true
		}
	}
	return context.WithValue(ctx, baseSelectionKey{}, selected)
}

// BaseSelection returns a copy of the allowed IDs and whether a limit applies.
func BaseSelection(ctx context.Context) ([]uint64, bool) {
	ids, restricted := ctx.Value(baseSelectionKey{}).([]uint64)
	return slices.Clone(ids), restricted
}
