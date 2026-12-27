package exec_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	tsvsheet "github.com/tsvsheet/go-tsvsheet"

	"github.com/tsvsheet/go-tq/internal/exec"
)

// TestProjectRagged asserts projection reads an empty cell for a column a
// ragged row lacks, and duplicates project twice.
func TestProjectRagged(t *testing.T) {
	t.Parallel()
	got := exec.Project(exec.Rows{{"a"}, {"b", "c"}}, exec.Positions{1, 0, 0})
	assert.Equal(t, exec.Rows{{"", "a", "a"}, {"c", "b", "b"}}, got)
}

// TestDropColsKeepsOrder asserts non-dropped cells keep their order, ragged
// tails included.
func TestDropColsKeepsOrder(t *testing.T) {
	t.Parallel()
	got := exec.DropCols(exec.Rows{{"a", "b", "c"}, {"a"}}, exec.Selection{1: true})
	assert.Equal(t, exec.Rows{{"a", "c"}, {"a"}}, got)
}

// TestDistinctRaggedEqualsEmpty asserts distinct compares by COLUMN, so a
// missing cell equals an empty one.
func TestDistinctRaggedEqualsEmpty(t *testing.T) {
	t.Parallel()
	got := exec.DistinctRows(exec.Rows{{"a"}, {"a", ""}, {"a", "x"}}, exec.Positions{0, 1})
	assert.Equal(t, exec.Rows{{"a"}, {"a", "x"}}, got)
}

// TestLimitOffsetBounds asserts the exact boundary behavior on both sides of
// the row count.
func TestLimitOffsetBounds(t *testing.T) {
	t.Parallel()
	want := assert.New(t)
	rows := exec.Rows{{"1"}, {"2"}}
	want.Equal(exec.Rows{{"1"}}, exec.LimitRows(rows, 1))
	want.Equal(rows, exec.LimitRows(rows, 2))
	want.Equal(rows, exec.LimitRows(rows, 3))
	want.Equal(exec.Rows{{"2"}}, exec.OffsetRows(rows, 1))
	want.Empty(exec.OffsetRows(rows, 2))
	want.Empty(exec.OffsetRows(rows, 3))
}

// TestGroupRowsCompileFailure asserts an aggregate whose height compiler
// fails surfaces the error from GroupRows.
func TestGroupRowsCompileFailure(t *testing.T) {
	t.Parallel()
	agg := exec.Agg{Name: "x", CompileAt: func(exec.Height) (tsvsheet.Expr, error) {
		return tsvsheet.Expr{}, assert.AnError
	}}
	_, err := exec.GroupRows(exec.Rows{{"k", "1"}}, 2, exec.Positions{0}, []exec.Agg{agg}, exec.Env{})
	require.Error(t, err)
	assert.ErrorIs(t, err, assert.AnError)
}
