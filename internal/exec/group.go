package exec

import tsvsheet "github.com/tsvsheet/go-tsvsheet"

// HeightCompiler compiles a group aggregate for a group of h rows, caching by
// height (the plan layer provides it, splicing whole-column ranges C1:Ch).
type HeightCompiler func(h Height) (tsvsheet.Expr, error)

// Agg is one compiled group aggregate.
type Agg struct {
	CompileAt HeightCompiler
	Name      ColumnLabel
}

// group is one partition: its rows and its first row's 1-based position.
type group struct {
	rows  Rows
	first RowNumber
}

// GroupRows partitions by key equality on raw cell text and emits one row per
// group in first-appearance order: key columns first, then one column per
// aggregate, each evaluated against the whole group's grid (§3, §5).
func GroupRows(rows Rows, width Width, keys Positions, aggs []Agg, env Env) (Rows, error) {
	groups := partition(rows, keys)
	out := make(Rows, 0, len(groups))
	for _, g := range groups {
		row, err := groupRow(g, width, keys, aggs, env)
		if err != nil {
			return nil, err
		}
		out = append(out, row)
	}
	return out, nil
}

// partition splits rows into groups by key, in first-appearance order.
func partition(rows Rows, keys Positions) []group {
	index := map[string]int{}
	groups := make([]group, 0)
	for i, row := range rows {
		k := keyOf(Row(row), keys)
		gi, ok := index[k]
		if !ok {
			gi = len(groups)
			index[k] = gi
			groups = append(groups, group{first: RowNumber(i + 1)})
		}
		groups[gi].rows = append(groups[gi].rows, row)
	}
	return groups
}

// groupRow emits one group's output row: the key cells from its first row,
// then each aggregate compiled for the group's height and evaluated against
// the group grid.
func groupRow(g group, width Width, keys Positions, aggs []Agg, env Env) ([]string, error) {
	grid := gridOf(g.rows, width)
	out := make([]string, 0, len(keys)+len(aggs))
	for _, at := range keys {
		out = append(out, cellAt(Row(g.rows[0]), at))
	}
	for _, a := range aggs {
		text, err := aggText(a, grid, env, g.first)
		if err != nil {
			return nil, err
		}
		out = append(out, text)
	}
	return out, nil
}

// aggText computes one aggregate cell, aborting under strict mode when the
// value is an error value (reported at the group's first input row).
func aggText(a Agg, grid tsvsheet.Grid, env Env, first RowNumber) (string, error) {
	expr, err := a.CompileAt(Height(len(grid)))
	if err != nil {
		return "", err
	}
	v, err := env.value(Compiled{Expr: expr, Name: a.Name}, grid, first)
	if err != nil {
		return "", err
	}
	return tsvsheet.FormatValue(v), nil
}
