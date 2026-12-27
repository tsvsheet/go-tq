// Package plan resolves and compiles a parsed program against a concrete
// table shape — the phase between parse and execution. Every column reference
// resolves against the header (or arity, headerless) before any row is
// processed (ErrUnknownColumn), raw A1/sheet-qualified references are rejected
// (ErrCellRef), name-requiring forms fail headerless (ErrHeaderless), and each
// stage expression is spliced to A1 form and compiled ONCE through the
// go-tsvsheet seam. The result is an executable step list over internal/exec.
package plan

import (
	tsvsheet "github.com/tsvsheet/go-tsvsheet"

	"github.com/tsvsheet/go-tq/internal/ast"
	"github.com/tsvsheet/go-tq/internal/exec"
)

// Shape is the input table's planning shape: its header (when present) and
// column count. Headerless width is the table's arity — its widest row.
type Shape struct {
	Header    []string
	Width     int
	HasHeader bool
}

// Options configures a plan: strict mode, the compute options every
// expression evaluation receives, and the expression compiler. The compiler has
// no default: a program passes Compile.
type Options struct {
	Compile  CompileFunc
	Compute  tsvsheet.ComputeOptions
	IsStrict bool
}

// step transforms the row stream; a transform becomes one through pure.
type step func(rows exec.Rows) (exec.Rows, error)

// transform is a step without a failure.
type transform func(rows exec.Rows) exec.Rows

// pure lifts an infallible transform into a step.
func pure(f transform) step {
	return func(rows exec.Rows) (exec.Rows, error) { return f(rows), nil }
}

// Plan is a program resolved and compiled against one table shape: the
// ordered executable steps and the output header.
type Plan struct {
	steps  []step
	header []string
}

// New plans prog against shape. Every plan-time failure — ErrUnknownColumn,
// ErrCellRef, ErrHeaderless, and a builder expression's ErrSyntax — surfaces
// here, before any row is processed.
func New(prog ast.Program, shape Shape, opts Options) (Plan, error) {
	p := planner{env: exec.Env{Pass: tsvsheet.NewPass(opts.Compute), IsStrict: opts.IsStrict}, compile: opts.Compile}
	s := schema{names: shape.Header, width: columnCount(shape.Width), hasHeader: shape.HasHeader}
	steps := make([]step, 0, len(prog.Stages))
	for _, st := range prog.Stages {
		stp, next, err := p.stage(st, s)
		if err != nil {
			return Plan{}, err
		}
		if stp != nil {
			steps = append(steps, stp)
		}
		s = next
	}
	return Plan{steps: steps, header: s.headerRow()}, nil
}

// Run executes every step over rows, in order.
func (p Plan) Run(rows exec.Rows) (exec.Rows, error) {
	var err error
	for _, stp := range p.steps {
		if rows, err = stp(rows); err != nil {
			return nil, err
		}
	}
	return rows, nil
}

// Header is the output header row — nil in headerless mode, where no header
// is emitted.
func (p Plan) Header() []string { return p.header }

// planner carries the per-run environment through stage planning.
type planner struct {
	compile CompileFunc
	env     exec.Env
}

// stage plans one stage: its executable step (nil for the header-only
// rename) and the schema it hands the next stage.
func (p planner) stage(st ast.Stage, s schema) (step, schema, error) {
	switch st.Verb {
	case ast.VerbSelect:
		return p.selectStage(st, s)
	case ast.VerbDrop:
		return p.dropStage(st, s)
	case ast.VerbWhere:
		return p.whereStage(st, s)
	case ast.VerbDerive:
		return p.deriveStage(st, s)
	case ast.VerbRename:
		return p.renameStage(st, s)
	case ast.VerbSort:
		return p.sortStage(st, s)
	case ast.VerbDistinct:
		return p.distinctStage(st, s)
	case ast.VerbLimit:
		return p.countStage(st, s, exec.LimitRows)
	case ast.VerbOffset:
		return p.countStage(st, s, exec.OffsetRows)
	case ast.VerbGroup:
	}
	return p.groupStage(st, s)
}
