package exec

import (
	"cmp"
	"slices"
	"strings"

	tsvsheet "github.com/tsvsheet/go-tsvsheet"
)

// Key is one resolved sort key: the column position and whether `-` reversed
// the key's entire order.
type Key struct {
	At           Position
	IsDescending bool
}

// Keys is a sort's resolved multi-key list.
type Keys []Key

// SortRows is the stable multi-key sort in the §5 total order. Rows with equal
// keys keep their order; the input slice is not changed.
func SortRows(rows Rows, keys Keys) Rows {
	out := slices.Clone(rows)
	slices.SortStableFunc(out, func(a, b []string) int { return compareRows(a, b, keys) })
	return out
}

// compareRows orders two rows by the first key that tells them apart.
func compareRows(a, b Row, keys Keys) int {
	for _, k := range keys {
		order := compareCells(cellText(cellAt(a, k.At)), cellText(cellAt(b, k.At)))
		if order != 0 && k.IsDescending {
			return -order
		}
		if order != 0 {
			return order
		}
	}
	return 0
}

// compareCells is the per-key total order: cells that a sheet reads as numbers
// come before the other cells; numbers order by size, and the other cells by the
// bytes of their text. The engine decides what a number is, so a sort and an
// expression agree on it.
func compareCells(a, b cellText) int {
	x, isXNumber := tsvsheet.ParseValue(tsvsheet.CellText(a)).Number()
	y, isYNumber := tsvsheet.ParseValue(tsvsheet.CellText(b)).Number()
	switch {
	case isXNumber && isYNumber:
		return cmp.Compare(x, y)
	case isXNumber:
		return -1
	case isYNumber:
		return 1
	default:
		return strings.Compare(string(a), string(b))
	}
}
