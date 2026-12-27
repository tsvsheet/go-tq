package tq

import (
	"bytes"
	"slices"
	"strings"

	tsvsheet "github.com/tsvsheet/go-tsvsheet"
)

// compute is the tsvsheet ComputeOptions pass-through the compute-first pass
// and every expression evaluation share.
func (o Options) compute() tsvsheet.ComputeOptions {
	return tsvsheet.ComputeOptions{At: o.At, Limits: o.Limits, Loader: o.Loader, Fetcher: o.Fetcher}
}

// computeFirst computes the sheet when the table holds formula cells and IsRaw
// is unset, so the query sees values, not formulas. The sheet is the table's own
// text: a table that WriteTable refuses is refused here too, because its rows
// would not read back as the same sheet. That refusal, a sheet over the limits,
// and a malformed formula cell are each go-tsvsheet's own error — an input-data failure, not a program error.
func computeFirst(t Table, opts Options) (Table, error) {
	if opts.IsRaw || !hasFormula(t) {
		return t, nil
	}
	var source bytes.Buffer
	if err := WriteTable(&source, t); err != nil {
		return Table{}, err
	}
	sheet, err := tsvsheet.ParseWith(source.Bytes(), opts.Limits)
	if err != nil {
		return Table{}, err
	}
	return splitGrid(sheet.ComputeWith(opts.compute()), withHeader(t.Header != nil)), nil
}

// hasFormula reports whether any cell — header included — is a formula.
func hasFormula(t Table) bool {
	return slices.ContainsFunc(gridOf(t), func(row []string) bool {
		return slices.ContainsFunc(row, func(cell string) bool { return strings.HasPrefix(cell, "=") })
	})
}
