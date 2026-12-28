package tq_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	tsvsheet "github.com/tsvsheet/go-tsvsheet"

	tq "github.com/tsvsheet/go-tq"
)

// TestSentinelsDistinct asserts the six tq sentinels are pairwise distinct and
// distinct from every go-tsvsheet sentinel, so errors.Is tells the engines
// apart (R8).
func TestSentinelsDistinct(t *testing.T) {
	t.Parallel()
	want := assert.New(t)
	tqErrs := []error{tq.ErrSyntax, tq.ErrUnknownColumn, tq.ErrCellRef, tq.ErrHeaderless, tq.ErrStrict, tq.ErrLimit}
	for i, a := range tqErrs {
		for j, b := range tqErrs {
			if i != j {
				want.NotErrorIs(a, b)
			}
		}
	}
	for _, theirs := range []error{
		tsvsheet.ErrSyntax, tsvsheet.ErrInvalidValue, tsvsheet.ErrNotFound, tsvsheet.ErrReadInput, tsvsheet.ErrWriteFile,
	} {
		for _, ours := range tqErrs {
			want.NotErrorIs(ours, theirs)
			want.NotErrorIs(theirs, ours)
		}
	}
}

// parseErr parses a query expected to fail and returns the error.
func parseErr(t *testing.T, query string) error {
	t.Helper()
	_, err := tq.Parse(tq.Query(query))
	require.Error(t, err, "query %q must fail", query)
	return err
}

// TestParseSyntaxErrors asserts ErrSyntax on every parse-failure class, with
// line/column detail attached.
func TestParseSyntaxErrors(t *testing.T) {
	t.Parallel()
	want := assert.New(t)
	for _, query := range []string{
		"",
		"nope",
		"SELECT name",
		"select [name",
		"select name |",
		"where [price] | round(2) > 3",
		"limit 1.5",
		"offset 2.5",
		"limit 99999999999999999999999",
		"select 2.5",
		"rename 1.5 as x",
		"sort 1.5",
		"distinct 1.5",
		"drop 0.5",
		"group 1.5 { x = 1 }",
	} {
		err := parseErr(t, query)
		want.True(errors.Is(err, tq.ErrSyntax), "query %q: %v", query, err)
	}

	err := parseErr(t, "select [name\nmore")
	require.ErrorIs(t, err, tq.ErrSyntax)
	want.Contains(err.Error(), "line")
	want.Contains(err.Error(), "column")
}

// TestParseRefusesTooManyTokens states the ceiling of a program: a query that
// could nest the parser past the stack of the process is ErrSyntax, whether it
// arrives as text or from the builder.
func TestParseRefusesTooManyTokens(t *testing.T) {
	t.Parallel()

	nested := strings.Repeat("(", 1_000_000)
	err := parseErr(t, "where "+nested)
	require.ErrorIs(t, err, tq.ErrSyntax)
	assert.Contains(t, err.Error(), "too many tokens")
	_, err = tq.NewProgram(tq.Where(tq.Expression(nested))).Run(tq.Table{}, tq.Options{})
	require.ErrorIs(t, err, tq.ErrSyntax)

	signs := strings.Repeat("-", 1<<15-3) // where, the number and the end are tokens too
	_, err = tq.Parse(tq.Query("where " + signs + "1"))
	require.NoError(t, err)
	require.ErrorIs(t, parseErr(t, "where -"+signs+"1"), tq.ErrSyntax)
}

// runErr runs a query over input expecting a run failure.
func runErr(t *testing.T, query, input string, opts tq.Options) error {
	t.Helper()
	_, err := runQuery(t, query, input, opts)
	require.Error(t, err, "query %q must fail", query)
	return err
}

// TestPlanUnknownColumn asserts ErrUnknownColumn for unresolved names and
// out-of-range indexes in every stage position.
func TestPlanUnknownColumn(t *testing.T) {
	t.Parallel()
	want := assert.New(t)
	for _, query := range []string{
		"select nope",
		"drop nope",
		"where [nope] > 1",
		"derive x = [nope]",
		"rename nope as x",
		"sort nope",
		"distinct nope",
		"group nope { n = counta([name]) }",
		"group lang { n = counta([nope]) }",
		"select [0]",
		"select [5]",
		"select [99999999999999999999999]",
		"select 5",
	} {
		err := runErr(t, query, repos, tq.Options{})
		want.True(errors.Is(err, tq.ErrUnknownColumn), "query %q: %v", query, err)
	}
}

// TestPlanCellRef asserts ErrCellRef for raw A1 references and sheet
// qualifiers anywhere in an expression (ADR 0002).
func TestPlanCellRef(t *testing.T) {
	t.Parallel()
	want := assert.New(t)
	for _, query := range []string{
		"where B2 > 0",
		"where [stars] > 0 | derive c = \"other.tsvt\"!A1",
		"derive c = sum(A1:A9)",
		"group lang { n = sum($B$2) }",
	} {
		err := runErr(t, query, repos, tq.Options{})
		want.True(errors.Is(err, tq.ErrCellRef), "query %q: %v", query, err)
	}
}

// TestPlanHeaderless asserts ErrHeaderless for rename and for any name
// reference in headerless mode (ADR 0003).
func TestPlanHeaderless(t *testing.T) {
	t.Parallel()
	want := assert.New(t)
	for _, query := range []string{
		"rename [1] as x",
		"select name",
		"where [name] = \"x\"",
		"sort name",
		"group lang { n = counta([1]) }",
	} {
		err := runErr(t, query, "a\tb\n", tq.Options{IsHeaderless: true})
		want.True(errors.Is(err, tq.ErrHeaderless), "query %q: %v", query, err)
	}
}

// TestPlanFailsBeforeRows asserts a plan failure in a LATER stage surfaces
// even though an earlier stage would already empty the stream — planning
// happens before any row is processed (R3).
func TestPlanFailsBeforeRows(t *testing.T) {
	t.Parallel()
	err := runErr(t, "limit 0 | select nope", repos, tq.Options{})
	assert.ErrorIs(t, err, tq.ErrUnknownColumn)
}

// TestStrict asserts ErrStrict on the first error value under Strict — in a
// where predicate, a derive assignment, and a group aggregate — naming the
// value, the column, and the 1-based input row.
func TestStrict(t *testing.T) {
	t.Parallel()
	want := assert.New(t)

	err := runErr(t, "where [stars] / 0 > 1", repos, tq.Options{IsStrict: true})
	require.ErrorIs(t, err, tq.ErrStrict)
	want.Contains(err.Error(), "#DIV/0!")
	want.Contains(err.Error(), "row 1")

	err = runErr(t, "derive bad = if([name] = \"beta\", 1/0, 1)", repos, tq.Options{IsStrict: true})
	require.ErrorIs(t, err, tq.ErrStrict)
	want.Contains(err.Error(), "column bad")
	want.Contains(err.Error(), "row 2")

	// #LIMIT! and an error value in the data count too; text that looks like an
	// error does not.
	for _, query := range []string{`derive big = rept("x", 10^9)`, `where rept("x", 10^9) = 1`} {
		err = runErr(t, query, repos, tq.Options{IsStrict: true})
		require.ErrorIs(t, err, tq.ErrStrict, query)
		want.Contains(err.Error(), "#LIMIT!")
	}
	require.ErrorIs(t, runErr(t, "derive b = [a]", "a\n#N/A\n", tq.Options{IsStrict: true}), tq.ErrStrict)
	text, err := runQuery(t, `derive b = "#N/A"`, "a\n1\n", tq.Options{IsStrict: true})
	require.NoError(t, err)
	want.Equal("a\tb\n1\t#N/A\n", text)

	err = runErr(t, "group lang { m = avg([name]) }", repos, tq.Options{IsStrict: true})
	require.ErrorIs(t, err, tq.ErrStrict)
	want.Contains(err.Error(), "column m")

	// Lenient mode lets the same programs run, the error values as data.
	_, err = runQuery(t, "derive bad = [stars] / 0", repos, tq.Options{})
	want.NoError(err)

	// A predicate that is not a boolean is no error even under strict: the row
	// drops without aborting.
	out, err := runQuery(t, "where [name]", repos, tq.Options{IsStrict: true})
	want.NoError(err)
	want.Equal("name\tstars\tforks\tlang\n", out)
}

// TestBuilderErrorsAtPlan asserts builder-only failure paths surface at Run's
// plan step: a malformed expression is ErrSyntax, a negative count is
// ErrSyntax (the grammar admits only non-negative literals).
func TestBuilderErrorsAtPlan(t *testing.T) {
	t.Parallel()
	want := assert.New(t)
	table, err := tq.ReadTable(strings.NewReader(repos), tq.Options{})
	require.NoError(t, err)

	for name, program := range map[string]tq.Program{
		"malformed where":       tq.NewProgram(tq.Where("1 +")),
		"trailing junk":         tq.NewProgram(tq.Where("1 2")),
		"malformed derive":      tq.NewProgram(tq.Derive(tq.Assignment{Name: "x", Expr: "sum("})),
		"malformed aggregate":   tq.NewProgram(tq.GroupBy([]tq.Column{"lang"}, tq.Assignment{Name: "x", Expr: ")"})),
		"negative limit count":  tq.NewProgram(tq.Limit(-1)),
		"negative offset count": tq.NewProgram(tq.Offset(-2)),
	} {
		_, err := program.Run(table, tq.Options{})
		require.Error(t, err, name)
		want.True(errors.Is(err, tq.ErrSyntax), "%s: %v", name, err)
	}
}

// TestReadTableLimit asserts ErrLimit when the input exceeds MaxCells — the
// rectangular rows × columns bound — and admission at or under it.
func TestReadTableLimit(t *testing.T) {
	t.Parallel()
	want := assert.New(t)

	_, err := tq.ReadTable(strings.NewReader(repos), tq.Options{MaxCells: 19})
	require.Error(t, err)
	want.True(errors.Is(err, tq.ErrLimit), "got %v", err)

	_, err = tq.ReadTable(strings.NewReader(repos), tq.Options{MaxCells: 1})
	want.ErrorIs(err, tq.ErrLimit, "one cell is a bound, not the absence of one")

	_, err = tq.ReadTable(strings.NewReader(repos), tq.Options{MaxCells: 20})
	want.NoError(err)

	_, err = tq.ReadTable(strings.NewReader(repos), tq.Options{})
	want.NoError(err)
}

// TestIndexesFollowTheWidthOfTheStageBefore asserts that a stage's last column
// is the last index the next one accepts: dropping takes one away, assigning a
// new name adds one, and a table without a cell has none.
func TestIndexesFollowTheWidthOfTheStageBefore(t *testing.T) {
	t.Parallel()
	want := assert.New(t)
	headerless := tq.Options{IsHeaderless: true}

	for _, tc := range []struct {
		accepted, refused, input string
		opts                     tq.Options
	}{
		{accepted: "drop stars | select [3]", refused: "drop stars | select [4]", input: repos},
		{accepted: "drop [2] | select [2]", refused: "drop [2] | select [3]", input: "a\tb\tc\n", opts: headerless},
		{accepted: "derive x = 1 | select [5]", refused: "derive x = 1 | select [6]", input: repos},
		{accepted: "derive x = 1 | select [2]", refused: "derive x = 1 | select [3]", input: "a\n", opts: headerless},
		{accepted: "limit 1", refused: "select [1]", input: "", opts: headerless},
	} {
		_, err := runQuery(t, tc.accepted, tc.input, tc.opts)
		want.NoError(err, tc.accepted)
		want.ErrorIs(runErr(t, tc.refused, tc.input, tc.opts), tq.ErrUnknownColumn, tc.refused)
	}
}

// TestStrictNamesTheFirstRowOfAGroup asserts the row a group's failure is
// reported at: the first input row of that group, counted from one.
func TestStrictNamesTheFirstRowOfAGroup(t *testing.T) {
	t.Parallel()

	err := runErr(t, "group lang { spread = 1 / (counta([name]) - 1) }", repos, tq.Options{IsStrict: true})
	require.ErrorIs(t, err, tq.ErrStrict)
	assert.Contains(t, err.Error(), "row 3")
}
