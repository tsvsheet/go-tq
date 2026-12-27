package tq_test

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	tsvsheet "github.com/tsvsheet/go-tsvsheet"

	tq "github.com/tsvsheet/go-tq"
)

// TestComputeFirstMalformedFormula asserts a malformed formula CELL surfaces
// as go-tsvsheet's syntax sentinel naming the cell — input data, not the
// program — and that Raw mode never parses it at all.
func TestComputeFirstMalformedFormula(t *testing.T) {
	t.Parallel()
	program, err := tq.Parse(tq.Query("limit 1"))
	require.NoError(t, err)
	table := tq.Table{Header: []string{"v"}, Rows: [][]string{{"=)"}}}

	_, err = program.Run(table, tq.Options{})
	require.Error(t, err)
	assert.ErrorIs(t, err, tsvsheet.ErrSyntax)
	assert.NotErrorIs(t, err, tq.ErrSyntax)

	out, err := program.Run(table, tq.Options{IsRaw: true})
	require.NoError(t, err)
	assert.Equal(t, [][]string{{"=)"}}, out.Rows)
}

// TestComputeFirstHeaderFormula asserts a formula in the HEADER row triggers
// the compute pass too, and the computed text becomes the column name.
func TestComputeFirstHeaderFormula(t *testing.T) {
	t.Parallel()
	got, err := runQuery(t, "select total", "=\"to\"&\"tal\"\n5\n", tq.Options{})
	require.NoError(t, err)
	assert.Equal(t, "total\n5\n", got)
}

// TestComputeSerializationMatchesWriter asserts the compute pass's grid
// serialization agrees with WriteTable byte for byte: computing a table read
// from TSV equals computing the sheet parsed from that same TSV directly.
func TestComputeSerializationMatchesWriter(t *testing.T) {
	t.Parallel()
	input := "name\tv\nx\t=1+1\ny\t3\n"
	table, err := tq.ReadTable(strings.NewReader(input), tq.Options{})
	require.NoError(t, err)
	var b strings.Builder
	require.NoError(t, tq.WriteTable(&b, table))
	require.Equal(t, input, b.String())

	sheet, err := tsvsheet.Parse([]byte(b.String()))
	require.NoError(t, err)
	grid := sheet.ComputeWith(tsvsheet.ComputeOptions{At: testClock()})

	program, err := tq.Parse(tq.Query("select v"))
	require.NoError(t, err)
	out, err := program.Run(table, tq.Options{At: testClock()})
	require.NoError(t, err)
	require.Len(t, out.Rows, 2)
	assert.Equal(t, grid[1][1], out.Rows[0][0])
	assert.Equal(t, grid[2][1], out.Rows[1][0])
}

// TestComputeRefusesATableThatWouldNotReadBack states that no row of a hand-built
// table is lost or split on the way to the compute pass.
func TestComputeRefusesATableThatWouldNotReadBack(t *testing.T) {
	t.Parallel()

	for name, cell := range map[string]string{
		"a comment line": "# x", "a TAB": "x\ty", "a line break": "x\ny",
	} {
		table := tq.Table{Header: []string{"a", "b"}, Rows: [][]string{{cell, "=1+1"}}}
		_, err := tq.NewProgram().Run(table, tq.Options{})
		require.ErrorIs(t, err, tsvsheet.ErrInvalidValue, name)
		_, err = tq.NewProgram().Run(table, tq.Options{IsRaw: true})
		require.NoError(t, err, name)
	}
}

// TestComputeHonorsTheLimits states that the compute pass loads no more cells
// than the caller's limits allow.
func TestComputeHonorsTheLimits(t *testing.T) {
	t.Parallel()

	limits := tsvsheet.DefaultLimits()
	limits.ResidentCells = 3
	_, err := runQuery(t, "limit 1", "a\tb\n1\t=1+1\n", tq.Options{Limits: limits})
	require.ErrorIs(t, err, tsvsheet.ErrDocTooLarge)
	limits.ResidentCells = 4
	got, err := runQuery(t, "limit 1", "a\tb\n1\t=1+1\n", tq.Options{Limits: limits})
	require.NoError(t, err)
	assert.Equal(t, "a\tb\n1\t2\n", got)
}

// TestComputeOpensSheetsThroughTheLoader states that both the compute pass and an
// expression reach the caller's loader, and that a run without one has #REF!.
func TestComputeOpensSheetsThroughTheLoader(t *testing.T) {
	t.Parallel()

	loader := func(_, ref tsvsheet.Path) (tsvsheet.Sheet, tsvsheet.Path, error) {
		sheet, err := tsvsheet.Parse([]byte("=output(42)\n"))
		return sheet, ref, err
	}
	const query, input = `derive c = sheet("x.tsvt")`, "a\n=sheet(\"x.tsvt\")\n"
	got, err := runQuery(t, query, input, tq.Options{Loader: loader})
	require.NoError(t, err)
	assert.Equal(t, "a\tc\n42\t42\n", got)
	got, err = runQuery(t, query, input, tq.Options{})
	require.NoError(t, err)
	assert.Equal(t, "a\tc\n#REF!\t#REF!\n", got)
}
