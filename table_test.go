package tq_test

import (
	"strings"
	"testing"
	"testing/iotest"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	tsvsheet "github.com/tsvsheet/go-tsvsheet"

	tq "github.com/tsvsheet/go-tq"
)

// TestReadTableComments asserts tsvsheet's comment semantics: a leading `#!`
// line and `# ` lines are skipped and occupy no row, while an error-value
// cell like `#N/A` is data.
func TestReadTableComments(t *testing.T) {
	t.Parallel()
	input := "#!/usr/bin/env tq\n# a comment\nname\tv\n# another\nx\t#N/A\n"
	table, err := tq.ReadTable(strings.NewReader(input), tq.Options{})
	require.NoError(t, err)
	assert.Equal(t, []string{"name", "v"}, table.Header)
	require.Len(t, table.Rows, 1)
	assert.Equal(t, []string{"x", "#N/A"}, table.Rows[0])
}

// TestReadTableHeaderModes asserts the header split: header-first by default,
// all rows data under IsHeaderless, and an empty input yielding an empty table in
// both modes.
func TestReadTableHeaderModes(t *testing.T) {
	t.Parallel()
	want := assert.New(t)

	headed, err := tq.ReadTable(strings.NewReader("h1\th2\na\tb\n"), tq.Options{})
	require.NoError(t, err)
	want.Equal([]string{"h1", "h2"}, headed.Header)
	want.Len(headed.Rows, 1)

	headless, err := tq.ReadTable(strings.NewReader("h1\th2\na\tb\n"), tq.Options{IsHeaderless: true})
	require.NoError(t, err)
	want.Nil(headless.Header)
	want.Len(headless.Rows, 2)

	empty, err := tq.ReadTable(strings.NewReader(""), tq.Options{})
	require.NoError(t, err)
	want.Nil(empty.Header)
	want.Empty(empty.Rows)
}

// TestRoundTrip asserts ReadTable→WriteTable is lossless for formula-free,
// comment-free tables (R7), ragged rows included.
func TestRoundTrip(t *testing.T) {
	t.Parallel()
	for _, input := range []string{
		"a\tb\n1\t2\n",
		"a\tb\tc\n1\n2\t3\n",
		"only\n",
		"",
	} {
		table, err := tq.ReadTable(strings.NewReader(input), tq.Options{})
		require.NoError(t, err)
		var b strings.Builder
		require.NoError(t, tq.WriteTable(&b, table))
		assert.Equal(t, input, b.String(), "input %q", input)
	}
}

// TestReadTableFailure asserts a reader failure passes through as
// go-tsvsheet's own read sentinel — an I/O failure, not a tq program error.
func TestReadTableFailure(t *testing.T) {
	t.Parallel()
	_, err := tq.ReadTable(iotest.ErrReader(assert.AnError), tq.Options{})
	require.Error(t, err)
	assert.ErrorIs(t, err, tsvsheet.ErrReadInput)
}

// failWriter fails every write.
type failWriter struct{}

// Write implements io.Writer, always failing.
func (failWriter) Write(_ []byte) (int, error) { return 0, assert.AnError }

// TestWriteTableFailure asserts a writer failure passes through as
// go-tsvsheet's own write sentinel.
func TestWriteTableFailure(t *testing.T) {
	t.Parallel()
	err := tq.WriteTable(failWriter{}, tq.Table{Header: []string{"a"}, Rows: [][]string{{"1"}}})
	require.Error(t, err)
	assert.ErrorIs(t, err, tsvsheet.ErrWriteFile)
}

// TestNoHeaderIgnoresHeaderField asserts Run under IsHeaderless treats only Rows
// as the table, whatever a hand-built Header holds.
func TestNoHeaderIgnoresHeaderField(t *testing.T) {
	t.Parallel()
	program, err := tq.Parse(tq.Query("select [1]"))
	require.NoError(t, err)
	out, err := program.Run(
		tq.Table{Header: []string{"ignored"}, Rows: [][]string{{"a"}}},
		tq.Options{IsHeaderless: true},
	)
	require.NoError(t, err)
	assert.Nil(t, out.Header)
	assert.Equal(t, [][]string{{"a"}}, out.Rows)
}

// TestWideRowsClipToHeader asserts header mode bounds every data row to the
// header's width (§2): a cell beyond the last header column is outside the
// table model, so every verb sees — and emits — the same clipped row.
func TestWideRowsClipToHeader(t *testing.T) {
	t.Parallel()
	in := tq.Table{Header: []string{"a", "b"}, Rows: [][]string{{"x", "y", "z"}, {"x", "y", "Q"}}}

	for query, want := range map[string][][]string{
		"limit 9":      {{"x", "y"}, {"x", "y"}},
		"drop b":       {{"x"}, {"x"}},
		"derive d = 1": {{"x", "y", "1"}, {"x", "y", "1"}},
		"distinct":     {{"x", "y"}},
		"select b":     {{"y"}, {"y"}},
	} {
		program, err := tq.Parse(tq.Query(query))
		require.NoError(t, err, query)
		out, err := program.Run(in, tq.Options{})
		require.NoError(t, err, query)
		assert.Equal(t, want, out.Rows, query)
	}
}

// TestRowsWithoutAHeaderAreHeaderless states that a hand-built table without a
// header keeps its cells: its columns have positions and no names.
func TestRowsWithoutAHeaderAreHeaderless(t *testing.T) {
	t.Parallel()

	table := tq.Table{Rows: [][]string{{"1", "2"}, {"3"}}}
	out, err := tq.NewProgram(tq.Select("2", "1")).Run(table, tq.Options{})
	require.NoError(t, err)
	assert.Nil(t, out.Header)
	assert.Equal(t, [][]string{{"2", "1"}, {"", "3"}}, out.Rows)

	_, err = tq.NewProgram(tq.Select("a")).Run(table, tq.Options{})
	require.ErrorIs(t, err, tq.ErrHeaderless)
	_, err = tq.NewProgram(tq.Select("a")).Run(tq.Table{Rows: table.Rows[:1]}, tq.Options{})
	require.ErrorIs(t, err, tq.ErrHeaderless, "one row is as headerless as two")
	_, err = tq.NewProgram(tq.Select("a")).Run(tq.Table{}, tq.Options{})
	require.ErrorIs(t, err, tq.ErrUnknownColumn, "an empty input in header mode has no column a")
}
