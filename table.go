package tq

import (
	"io"

	tsvsheet "github.com/tsvsheet/go-tsvsheet"

	"github.com/tsvsheet/go-tq/internal/constants"
)

// Table is the data model: an optional header row plus data rows of raw cell
// texts. Rows with a nil Header are headerless. Rows may be ragged; a reference
// to a column a row lacks reads an empty cell. Constructed by ReadTable, emitted
// by WriteTable.
type Table struct {
	Header []string
	Rows   [][]string
}

// tableWidth is a table's column count.
type tableWidth int

// arity is the widest row's cell count.
func arity(rows tsvsheet.Grid) tableWidth {
	width := 0
	for _, row := range rows {
		width = max(width, len(row))
	}
	return tableWidth(width)
}

// withHeader tells splitGrid whether the grid's first row is a header.
type withHeader bool

// splitGrid rebuilds a Table from a grid, splitting off the header row when
// the grid carries one.
func splitGrid(grid tsvsheet.Grid, hasHeader withHeader) Table {
	if !hasHeader || len(grid) == 0 {
		return Table{Rows: grid}
	}
	return Table{Header: grid[0], Rows: grid[1:]}
}

// gridOf lays the table out as one grid, header row first when present.
func gridOf(t Table) tsvsheet.Grid {
	if t.Header == nil {
		return t.Rows
	}
	grid := make(tsvsheet.Grid, 0, len(t.Rows)+1)
	grid = append(grid, t.Header)
	return append(grid, t.Rows...)
}

// ReadTable reads a TSV grid with tsvsheet's comment semantics (a leading
// `#!` first line and any `# ` line are skipped), splits the header (all rows
// are data under IsHeaderless), and enforces opts.MaxCells (ErrLimit). A read failure passes
// through as go-tsvsheet's own sentinel.
func ReadTable(r io.Reader, opts Options) (Table, error) {
	grid, err := tsvsheet.ReadTSV(r)
	if err != nil {
		return Table{}, err
	}
	if err := checkCells(grid, cellCeiling(opts.MaxCells)); err != nil {
		return Table{}, err
	}
	return splitGrid(grid, withHeader(!opts.IsHeaderless)), nil
}

// cellCeiling is the MaxCells input ceiling; 0 or below is unbounded.
type cellCeiling int

// checkCells enforces the MaxCells input ceiling: rows × columns (the
// rectangular bound over the widest row).
func checkCells(grid tsvsheet.Grid, maxCells cellCeiling) error {
	if maxCells <= 0 {
		return nil
	}
	rows, cols := len(grid), int(arity(grid))
	if rows*cols > int(maxCells) {
		return constants.ErrLimit.With(nil, "rows", rows, "columns", cols, "max", maxCells)
	}
	return nil
}

// WriteTable writes the table as TSV — header row first when present, each
// row newline-terminated — via go-tsvsheet's grid writer. A write failure
// passes through as go-tsvsheet's own sentinel.
func WriteTable(w io.Writer, t Table) error {
	return tsvsheet.WriteTSV(w, gridOf(t))
}
