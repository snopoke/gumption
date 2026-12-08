package domain

import (
	"cmp"
	"maps"
	"slices"
	"strings"
)

// The comparisons below give a total order over field values. Merge uses them
// only to break ties between two values whose events share a timestamp and an
// event ID, so that the result does not depend on argument order.

// compareTags orders tag maps by their sorted keys, then by the values in key
// order. nil and empty compare equal.
func compareTags(a, b map[string]string) int {
	ak := slices.Sorted(maps.Keys(a))
	bk := slices.Sorted(maps.Keys(b))
	if c := slices.Compare(ak, bk); c != 0 {
		return c
	}
	for _, k := range ak {
		if c := strings.Compare(a[k], b[k]); c != 0 {
			return c
		}
	}
	return 0
}

// compareDuration orders absent before any value.
func compareDuration(a, b *int64) int {
	switch {
	case a == nil && b == nil:
		return 0
	case a == nil:
		return -1
	case b == nil:
		return 1
	}
	return cmp.Compare(*a, *b)
}

// compareErrors orders absent before any value, then field by field.
func compareErrors(a, b *ErrorInfo) int {
	switch {
	case a == nil && b == nil:
		return 0
	case a == nil:
		return -1
	case b == nil:
		return 1
	}
	if c := cmp.Or(
		strings.Compare(a.Type, b.Type),
		strings.Compare(a.Message, b.Message),
		strings.Compare(a.Fingerprint, b.Fingerprint),
	); c != 0 {
		return c
	}
	return slices.CompareFunc(a.Stack, b.Stack, compareFrames)
}

func compareFrames(a, b Frame) int {
	return cmp.Or(
		strings.Compare(a.Filename, b.Filename),
		strings.Compare(a.Function, b.Function),
		strings.Compare(a.Module, b.Module),
		cmp.Compare(a.Lineno, b.Lineno),
		strings.Compare(a.ContextLine, b.ContextLine),
		compareBool(a.InApp, b.InApp),
	)
}

func compareBool(a, b bool) int {
	switch {
	case a == b:
		return 0
	case a:
		return 1
	}
	return -1
}
