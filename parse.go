package tq

import (
	"github.com/tsvsheet/go-tq/internal/ast"
)

// Query is tq source text — a pipeline of stages separated by `|`.
type Query string

// Parse parses and validates a whole pipeline; a failure is ErrSyntax with
// line/column detail. There are no partial programs.
func Parse(q Query) (Program, error) {
	prog, err := ast.ParseProgram(ast.ProgramText(q))
	if err != nil {
		return Program{}, err
	}
	return Program{prog: prog}, nil
}
