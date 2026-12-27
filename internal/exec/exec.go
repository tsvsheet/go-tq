// Package exec executes planned pipeline stages over the table model
// (SPECIFICATION §3–§6): plain verbs over rows of raw cell texts, with every
// expression already resolved and compiled by internal/plan and evaluated
// through the go-tsvsheet seam. Executors do not change their input rows — a
// Program is reusable across concurrent runs — and a reference to a cell a
// ragged row lacks reads an empty cell (§2).
package exec

import (
	"strconv"
	"strings"

	tsvsheet "github.com/tsvsheet/go-tsvsheet"

	"github.com/tsvsheet/go-tq/internal/constants"
)

// Rows is the data-row stream a pipeline transforms; rows may be ragged.
type Rows [][]string

// Row is one data row of raw cell texts.
type Row []string

// Width is a stage's input column count — the schema width its expressions
// were compiled against.
type Width int

// Height is a group's row count — the shape a group aggregate is compiled for.
type Height int

// Position is a 0-based resolved column index.
type Position int

// Positions is an ordered list of resolved column indexes.
type Positions []Position

// Selection is a set of resolved column indexes (drop columns).
type Selection map[Position]bool

// Count is a limit/offset row count.
type Count int

// RowNumber is a 1-based row position within a stage's input, as strict-mode
// reports name it.
type RowNumber int

// ColumnLabel names the source of a value in a strict-mode report: the target
// column of a derive/aggregate assignment, or a where predicate's source text.
type ColumnLabel string

// cellText is one cell's raw text.
type cellText string

// Env is the per-run evaluation environment shared by every stage: the engine
// pass that evaluates every expression, and strict mode.
type Env struct {
	Pass     tsvsheet.Pass
	IsStrict bool
}

// value evaluates a compiled expression against a grid. In strict mode an error
// value is ErrStrict: it names the value, the column or predicate that produced
// it, and the row's 1-based position in the failing stage's input.
func (e Env) value(cell Compiled, g tsvsheet.Grid, at RowNumber) (tsvsheet.Value, error) {
	v := e.Pass.Eval(cell.Expr, g)
	if e.IsStrict && v.IsError() {
		return tsvsheet.Value{}, constants.ErrStrict.With(nil,
			"value", tsvsheet.FormatValue(v), "column", cell.Name, "row", at)
	}
	return v, nil
}

// Compiled is one compiled stage expression with the label strict reports use.
type Compiled struct {
	Expr tsvsheet.Expr
	Name ColumnLabel
}

// Predicate is a compiled where predicate and the width of the rows it reads.
type Predicate struct {
	Cell  Compiled
	Width Width
}

// Assign is one compiled derive assignment: the expression and its resolved
// target — an existing position to replace in place, or the row's current
// width to append. The planner produces no other position.
type Assign struct {
	Cell Compiled
	At   Position
}

// cellAt reads the cell at a column position; a ragged row reads empty (§2).
func cellAt(row Row, at Position) string {
	if int(at) < len(row) {
		return row[at]
	}
	return ""
}

// padded is row normalized to width cells: short rows pad with empty
// cells, cells beyond the schema have no column and are dropped. The result is a
// fresh slice.
func padded(row Row, width Width) []string {
	out := make([]string, width)
	copy(out, row)
	return out
}

// rowGrid is the one-row synthetic grid a row-stage expression evaluates
// against: the row's cells laid out as columns A1, B1, ….
func rowGrid(row Row, width Width) tsvsheet.Grid {
	return tsvsheet.Grid{padded(row, width)}
}

// gridOf is the synthetic grid of a whole group, one grid row per table row.
func gridOf(rows Rows, width Width) tsvsheet.Grid {
	g := make(tsvsheet.Grid, len(rows))
	for i, row := range rows {
		g[i] = padded(Row(row), width)
	}
	return g
}

// Project keeps the listed columns, in order; duplicates repeat.
func Project(rows Rows, at Positions) Rows {
	out := make(Rows, len(rows))
	for i, row := range rows {
		cells := make([]string, len(at))
		for j, p := range at {
			cells[j] = cellAt(Row(row), p)
		}
		out[i] = cells
	}
	return out
}

// DropCols removes the selected columns; every other cell keeps its order.
func DropCols(rows Rows, dropped Selection) Rows {
	out := make(Rows, len(rows))
	for i, row := range rows {
		out[i] = dropRow(Row(row), dropped)
	}
	return out
}

// dropRow filters one row's cells by position.
func dropRow(row Row, dropped Selection) []string {
	cells := make([]string, 0, len(row))
	for i, c := range row {
		if !dropped[Position(i)] {
			cells = append(cells, c)
		}
	}
	return cells
}

// Filter keeps rows whose predicate value is the boolean TRUE (§6). Any other
// value drops the row, the number 1 and the text TRUE included; under strict mode
// an error value aborts instead. Each row costs one evaluation.
func Filter(rows Rows, p Predicate, env Env) (Rows, error) {
	out := make(Rows, 0, len(rows))
	for i, row := range rows {
		v, err := env.value(p.Cell, rowGrid(row, p.Width), RowNumber(i+1))
		if err != nil {
			return nil, err
		}
		if v.IsTrue() {
			out = append(out, row)
		}
	}
	return out, nil
}

// DeriveRows applies the assignments to every row, left to right, appending or
// replacing in place (§3); each row is normalized to the stage width first so
// an appended column lands at a consistent position.
func DeriveRows(rows Rows, width Width, assigns []Assign, env Env) (Rows, error) {
	out := make(Rows, 0, len(rows))
	for i, row := range rows {
		derived, err := deriveRow(Row(row), width, assigns, env, RowNumber(i+1))
		if err != nil {
			return nil, err
		}
		out = append(out, derived)
	}
	return out, nil
}

// deriveRow computes one row's assignments in order; later ones see earlier
// results because the row (and its evaluation grid) grows as it goes.
func deriveRow(row Row, width Width, assigns []Assign, env Env, at RowNumber) ([]string, error) {
	cur := padded(row, width)
	for _, a := range assigns {
		v, err := env.value(a.Cell, tsvsheet.Grid{cur}, at)
		if err != nil {
			return nil, err
		}
		cur = place(cur, a.At, cellText(tsvsheet.FormatValue(v)))
	}
	return cur, nil
}

// place writes text at an existing position, or appends it as the next column.
func place(cells Row, at Position, text cellText) []string {
	if int(at) < len(cells) {
		cells[at] = string(text)
		return cells
	}
	return append(cells, string(text))
}

// LimitRows keeps the first n rows; a bound beyond the row count keeps all.
func LimitRows(rows Rows, n Count) Rows {
	if int(n) >= len(rows) {
		return rows
	}
	return rows[:n]
}

// OffsetRows skips the first n rows; a bound beyond the row count skips all.
func OffsetRows(rows Rows, n Count) Rows {
	if int(n) >= len(rows) {
		return Rows{}
	}
	return rows[n:]
}

// DistinctRows keeps the first row per key, comparing raw cell text (§3); the
// plan expands whole-row distinct to every schema column.
func DistinctRows(rows Rows, at Positions) Rows {
	seen := map[string]bool{}
	out := make(Rows, 0, len(rows))
	for _, row := range rows {
		k := keyOf(Row(row), at)
		if seen[k] {
			continue
		}
		seen[k] = true
		out = append(out, row)
	}
	return out
}

// keyOf is a row's raw-text key over the given columns. Each cell goes in with
// its length, so two different rows have two different keys, whatever their cells
// hold.
func keyOf(row Row, at Positions) string {
	var key strings.Builder
	for _, p := range at {
		cell := cellAt(row, p)
		_, _ = key.WriteString(strconv.Itoa(len(cell)) + ":" + cell)
	}
	return key.String()
}
