package plan

import (
	tsvsheet "github.com/tsvsheet/go-tsvsheet"

	"github.com/tsvsheet/go-tq/internal/ast"
	"github.com/tsvsheet/go-tq/internal/constants"
	"github.com/tsvsheet/go-tq/internal/exec"
)

// selectStage projects and reorders to the listed columns.
func (p planner) selectStage(st ast.Stage, s schema) (step, schema, error) {
	at, err := s.resolveAll(st.Columns)
	if err != nil {
		return nil, schema{}, err
	}
	return pure(func(rows exec.Rows) exec.Rows { return exec.Project(rows, at) }), s.project(at), nil
}

// dropStage removes the listed columns; everything else keeps its order.
func (p planner) dropStage(st ast.Stage, s schema) (step, schema, error) {
	at, err := s.resolveAll(st.Columns)
	if err != nil {
		return nil, schema{}, err
	}
	set := exec.Selection{}
	for _, a := range at {
		set[a] = true
	}
	return pure(func(rows exec.Rows) exec.Rows { return exec.DropCols(rows, set) }), s.drop(set), nil
}

// whereStage compiles the predicate; a strict report names it by its source.
func (p planner) whereStage(st ast.Stage, s schema) (step, schema, error) {
	ep, err := p.exprPlan(st.Expr, s)
	if err != nil {
		return nil, schema{}, err
	}
	expr, err := p.compile(ep.splice(rowRef))
	if err != nil {
		return nil, schema{}, err
	}
	pred := exec.Predicate{
		Cell:  exec.Compiled{Expr: expr, Name: exec.ColumnLabel(st.Expr.Src)},
		Width: exec.Width(s.width),
	}
	return func(rows exec.Rows) (exec.Rows, error) { return exec.Filter(rows, pred, p.env) }, s, nil
}

// deriveStage compiles each assignment against the schema as it grows, so
// later assignments see earlier results (§3).
func (p planner) deriveStage(st ast.Stage, s schema) (step, schema, error) {
	width := exec.Width(s.width)
	assigns := make([]exec.Assign, 0, len(st.Assigns))
	cur := s
	for _, a := range st.Assigns {
		asg, next, err := p.assign(a, cur)
		if err != nil {
			return nil, schema{}, err
		}
		assigns = append(assigns, asg)
		cur = next
	}
	return func(rows exec.Rows) (exec.Rows, error) {
		return exec.DeriveRows(rows, width, assigns, p.env)
	}, cur, nil
}

// assign compiles one derive assignment and resolves its target: replace in
// place when the name already exists, append otherwise.
func (p planner) assign(a ast.Assignment, s schema) (exec.Assign, schema, error) {
	ep, err := p.exprPlan(a.Expr, s)
	if err != nil {
		return exec.Assign{}, schema{}, err
	}
	expr, err := p.compile(ep.splice(rowRef))
	if err != nil {
		return exec.Assign{}, schema{}, err
	}
	at, next := s.target(headerName(a.Name))
	return exec.Assign{Cell: exec.Compiled{Expr: expr, Name: exec.ColumnLabel(a.Name)}, At: at}, next, nil
}

// renameStage relabels without moving — a header-only change with no
// executable step. Every pair names a column of the stage's input, so two columns
// can trade names. Headerless mode has no names to change (ErrHeaderless).
func (p planner) renameStage(st ast.Stage, s schema) (step, schema, error) {
	if !s.hasHeader {
		return nil, schema{}, constants.ErrHeaderless.With(nil, "verb", ast.VerbRename)
	}
	next := s
	for _, r := range st.Renames {
		at, err := s.resolve(r.From)
		if err != nil {
			return nil, schema{}, err
		}
		next = next.rename(at, headerName(r.To))
	}
	return nil, next, nil
}

// sortStage resolves the multi-key list for the stable §5 total-order sort.
func (p planner) sortStage(st ast.Stage, s schema) (step, schema, error) {
	keys := make(exec.Keys, 0, len(st.Keys))
	for _, k := range st.Keys {
		at, err := s.resolve(k.Col)
		if err != nil {
			return nil, schema{}, err
		}
		keys = append(keys, exec.Key{At: at, IsDescending: k.IsDescending})
	}
	return pure(func(rows exec.Rows) exec.Rows { return exec.SortRows(rows, keys) }), s, nil
}

// distinctStage resolves the key columns; no columns means whole-row, which
// expands to every schema column.
func (p planner) distinctStage(st ast.Stage, s schema) (step, schema, error) {
	at, err := s.resolveAll(st.Columns)
	if err != nil {
		return nil, schema{}, err
	}
	if len(st.Columns) == 0 {
		at = allPositions(s.width)
	}
	return pure(func(rows exec.Rows) exec.Rows { return exec.DistinctRows(rows, at) }), s, nil
}

// counted is a transform with a row count: LimitRows or OffsetRows.
type counted func(rows exec.Rows, n exec.Count) exec.Rows

// countStage plans limit/offset. The grammar only admits non-negative
// literals; a negative builder count is rejected at program build (§3).
func (p planner) countStage(st ast.Stage, s schema, keep counted) (step, schema, error) {
	if st.Count < 0 {
		return nil, schema{}, constants.ErrSyntax.With(nil,
			"message", "negative count", "verb", st.Verb, "number", st.Count)
	}
	return pure(func(rows exec.Rows) exec.Rows { return keep(rows, exec.Count(st.Count)) }), s, nil
}

// groupStage resolves the key columns and compiles each aggregate with a
// per-height compiler (validated eagerly at height 1, so a seam failure
// surfaces at plan time, and cached — one CompileExpr per unique height).
func (p planner) groupStage(st ast.Stage, s schema) (step, schema, error) {
	keys, err := s.resolveAll(st.Columns)
	if err != nil {
		return nil, schema{}, err
	}
	width := exec.Width(s.width)
	aggs := make([]exec.Agg, 0, len(st.Assigns))
	for _, a := range st.Assigns {
		agg, err := p.agg(a, s)
		if err != nil {
			return nil, schema{}, err
		}
		aggs = append(aggs, agg)
	}
	return func(rows exec.Rows) (exec.Rows, error) {
		return exec.GroupRows(rows, width, keys, aggs, p.env)
	}, s.grouped(keys, st.Assigns), nil
}

// agg plans one aggregate assignment: column references denote whole-column
// ranges across the group (§5), compiled per group height.
func (p planner) agg(a ast.Assignment, s schema) (exec.Agg, error) {
	ep, err := p.exprPlan(a.Expr, s)
	if err != nil {
		return exec.Agg{}, err
	}
	comp := p.heightCompiler(ep)
	if _, err := comp(1); err != nil {
		return exec.Agg{}, err
	}
	return exec.Agg{Name: exec.ColumnLabel(a.Name), CompileAt: comp}, nil
}

// heightCompiler builds the caching per-height compiler for one aggregate.
func (p planner) heightCompiler(ep exprPlan) exec.HeightCompiler {
	cache := map[exec.Height]tsvsheet.Expr{}
	return func(h exec.Height) (tsvsheet.Expr, error) {
		if expr, ok := cache[h]; ok {
			return expr, nil
		}
		expr, err := p.compile(ep.splice(rangeRefAt(h)))
		if err != nil {
			return tsvsheet.Expr{}, err
		}
		cache[h] = expr
		return expr, nil
	}
}

// allPositions is 0..width-1 — the whole-row key set.
func allPositions(width columnCount) exec.Positions {
	at := make(exec.Positions, width)
	for i := range at {
		at[i] = exec.Position(i)
	}
	return at
}
