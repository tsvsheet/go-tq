package tq

import (
	"slices"
	"time"

	tsvsheet "github.com/tsvsheet/go-tsvsheet"

	"github.com/tsvsheet/go-tq/internal/ast"
	"github.com/tsvsheet/go-tq/internal/exec"
	"github.com/tsvsheet/go-tq/internal/plan"
)

// Program is a parsed, unplanned pipeline of stages: an immutable value,
// reusable and safe for concurrent Runs. Parse and the builder (NewProgram
// with the per-verb stage constructors) produce identical Programs.
type Program struct {
	prog ast.Program
}

// Options is the per-run configuration. The zero value means: header-first,
// lenient, compute-first, unbounded input, default engine limits, and embeds
// and imports disabled (nil Loader/Fetcher).
type Options struct {
	// At is the compute-pass clock volatile functions read.
	At time.Time
	// Fetcher serves IMPORT* functions; nil disables them (#IMPORT!).
	Fetcher tsvsheet.Fetcher
	// Loader resolves SHEET(...) embeds; nil disables them (#REF!).
	Loader tsvsheet.Loader
	// Limits bounds engine allocations during the compute pass and expression
	// evaluation; the zero value selects the engine's defaults.
	Limits tsvsheet.Limits
	// MaxCells is the input ceiling ReadTable admits — rows × columns; 0 is
	// unbounded. Exceeding it is ErrLimit.
	MaxCells int
	// IsHeaderless treats every row as data: column references are positional
	// only, rename is ErrHeaderless, and no header is emitted.
	IsHeaderless bool
	// IsStrict aborts the run with ErrStrict on the first expression
	// evaluation that produces an error value.
	IsStrict bool
	// IsRaw skips the compute-first pass: every cell is verbatim text,
	// formula cells included.
	IsRaw bool
}

// Run plans the program against t's header (or arity, headerless) and
// executes every stage. Plan-time failures — ErrUnknownColumn, ErrCellRef,
// ErrHeaderless, a builder expression's ErrSyntax — surface before any row is
// processed. When the input holds formula cells and IsRaw is unset, the sheet
// is computed first and the query runs over the computed values (ADR 0003).
// The returned Table shares no storage with t: a change to one leaves the
// other as it was.
func (p Program) Run(t Table, opts Options) (Table, error) {
	if opts.IsHeaderless {
		t.Header = nil
	}
	tbl, err := computeFirst(t, opts)
	if err != nil {
		return Table{}, err
	}
	shape := shapeOf(tbl, opts)
	pl, err := plan.New(p.prog, shape, plan.Options{
		Compile: plan.Compile, IsStrict: opts.IsStrict, Compute: opts.compute(),
	})
	if err != nil {
		return Table{}, err
	}
	rows, err := pl.Run(exec.Rows(clipped(tbl.Rows, shape)))
	if err != nil {
		return Table{}, err
	}
	return Table{Header: slices.Clone(pl.Header()), Rows: cloneRows(rows)}, nil
}

// clipped bounds every data row to the header's width (§2): a cell beyond the
// last header column is outside the table model — no reference can reach it —
// so it stays out of the pipeline. Headerless mode is untouched: there the
// schema width is the arity, the widest row.
func clipped(rows [][]string, s plan.Shape) [][]string {
	if !s.HasHeader {
		return rows
	}
	out := make([][]string, len(rows))
	for i, row := range rows {
		out[i] = row[:min(len(row), s.Width)]
	}
	return out
}

// cloneRows deep-copies the row structure (cell strings are immutable), so a
// returned Table shares no slice storage with the run's input.
func cloneRows(rows exec.Rows) [][]string {
	out := make([][]string, len(rows))
	for i, row := range rows {
		out[i] = slices.Clone(row)
	}
	return out
}

// shapeOf is t's planning shape: the header and its width, or — for a table
// without a header — its arity, the widest row. An empty input has no header
// either, but in header mode it plans as a table without columns, so a program
// that names a column reports the column and not the mode.
func shapeOf(t Table, opts Options) plan.Shape {
	if t.Header == nil && (opts.IsHeaderless || len(t.Rows) > 0) {
		return plan.Shape{Width: int(arity(t.Rows))}
	}
	return plan.Shape{Header: t.Header, Width: len(t.Header), HasHeader: true}
}
