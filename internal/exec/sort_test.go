package exec_test

import (
	"strconv"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/tsvsheet/go-tq/internal/exec"
)

// TestSortTotalOrder states the order of §5 on one column that holds a cell of
// each class: numbers by size, then every other cell by the bytes of its text.
// The spellings that a sheet reads as text — NaN, Inf, a hexadecimal float, an
// underscore, a number past the range — are text here too.
func TestSortTotalOrder(t *testing.T) {
	t.Parallel()

	want := []string{
		"-1e3", "-2.5", "0", "+4", "9", "10", "1e3",
		"", " 3", "0x1p4", "1_0", "1abc", "1e999", "#N/A", "FALSE", "Inf", "NaN", "TRUE", "inf", "nan", "x",
	}
	rows := make(exec.Rows, 0, len(want))
	for i := range want {
		rows = append(rows, []string{want[(i*8+5)%len(want)]}) // 8 and 21 share no factor, so this is a permutation
	}
	got := make([]string, 0, len(want))
	for _, row := range exec.SortRows(rows, exec.Keys{{At: 0}}) {
		got = append(got, row[0])
	}
	assert.Equal(t, want[:7], got[:7])
	assert.IsIncreasing(t, got[7:], "text sorts by its bytes")
	assert.ElementsMatch(t, want, got)
}

// TestSortByTwoKeys states that a later key decides only between rows that the
// earlier keys call equal, and that each key has its own direction.
func TestSortByTwoKeys(t *testing.T) {
	t.Parallel()

	rows := exec.Rows{{"b", "1"}, {"a", "1"}, {"b", "2"}, {"a", "2"}, {"a", "1.0"}}
	got := exec.SortRows(rows, exec.Keys{{At: 0}, {At: 1, IsDescending: true}})
	assert.Equal(t, exec.Rows{{"a", "2"}, {"a", "1"}, {"a", "1.0"}, {"b", "2"}, {"b", "1"}}, got)
}

// TestSortStableAndDescending asserts stability for equal keys and that `-`
// reverses the ENTIRE key order — non-numbers first descending.
func TestSortStableAndDescending(t *testing.T) {
	t.Parallel()
	want := assert.New(t)

	stable := exec.SortRows(exec.Rows{{"1", "first"}, {"1", "second"}, {"0", "third"}}, exec.Keys{{At: 0}})
	want.Equal(exec.Rows{{"0", "third"}, {"1", "first"}, {"1", "second"}}, stable)

	desc := exec.SortRows(exec.Rows{{"9"}, {"x"}, {"10"}}, exec.Keys{{At: 0, IsDescending: true}})
	want.Equal(exec.Rows{{"x"}, {"10"}, {"9"}}, desc)
}

// TestSortDoesNotMutateInput asserts the input slice order is untouched.
func TestSortDoesNotMutateInput(t *testing.T) {
	t.Parallel()
	rows := exec.Rows{{"2"}, {"1"}}
	_ = exec.SortRows(rows, exec.Keys{{At: 0}})
	assert.Equal(t, exec.Rows{{"2"}, {"1"}}, rows)
}

// TestSortKeepsTheOrderOfEqualRows states stability on more rows than a short
// sort handles by insertion: the rows of one key stay in their input order.
func TestSortKeepsTheOrderOfEqualRows(t *testing.T) {
	t.Parallel()

	const rows = 500
	input := make(exec.Rows, 0, rows)
	for i := range rows {
		input = append(input, []string{strconv.Itoa(i % 3), strconv.Itoa(i)})
	}
	want := make(exec.Rows, 0, rows)
	for key := range 3 {
		for i := key; i < rows; i += 3 {
			want = append(want, input[i])
		}
	}
	assert.Equal(t, want, exec.SortRows(input, exec.Keys{{At: 0}}))
}
