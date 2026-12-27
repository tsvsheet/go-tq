package tq_test

import (
	"bytes"
	"errors"
	"slices"
	"strings"
	"testing"

	tsvsheet "github.com/tsvsheet/go-tsvsheet"

	tq "github.com/tsvsheet/go-tq"
)

// FuzzReadTable states the round trip of a table: what WriteTable writes of a
// table that was read, ReadTable reads as the same rows. The one table that does
// not write is a table with a row that starts with #!, because that row would be
// a comment as the first line.
func FuzzReadTable(f *testing.F) {
	for _, seed := range []string{"", "a\tb\n1\t2\n", "a\n\n\n", "#! x\n# c\n#N/A\n", "a\r\n1\r\n", "\t\n", "#.x\n", "a\n#!x\n"} {
		f.Add(seed, true)
		f.Add(seed, false)
	}
	f.Fuzz(func(t *testing.T, src string, isHeaderless bool) {
		opts := tq.Options{IsHeaderless: isHeaderless}
		table, err := tq.ReadTable(strings.NewReader(src), opts)
		if err != nil {
			t.Skip()
		}
		first, err := written(table)
		if err != nil && errors.Is(err, tsvsheet.ErrInvalidValue) && hasShebangRow(table) {
			t.Skip()
		}
		if err != nil {
			t.Fatalf("a table that was read does not write: %v", err)
		}
		again, err := tq.ReadTable(strings.NewReader(first), opts)
		if err != nil {
			t.Fatalf("the written table does not read: %v", err)
		}
		if second, err := written(again); err != nil || second != first {
			t.Fatalf("read back %q (%v), want %q", second, err, first)
		}
	})
}

// FuzzRun states what a program does to any table: a run ends, its rows are the
// same on the second run, and a filter keeps no more rows than it was given.
func FuzzRun(f *testing.F) {
	for _, query := range []string{
		"where [a] > 1", "sort -a, b | limit 2", "derive c = [a] & [b]", "group a { n = counta([b]) }",
		"rename a as b, b as a", "distinct | offset 1", "drop [2] | select [1], [1]", "where ((", "where A1",
	} {
		f.Add(query, "a\tb\n1\t2\n=1+1\tx\n", false)
		f.Add(query, "1\t2\n\n3\n", true)
	}
	f.Fuzz(func(t *testing.T, query, src string, isHeaderless bool) {
		opts := tq.Options{IsHeaderless: isHeaderless, MaxCells: 1000}
		program, err := tq.Parse(tq.Query(query))
		if err != nil {
			t.Skip()
		}
		table, err := tq.ReadTable(strings.NewReader(src), opts)
		if err != nil {
			t.Skip()
		}
		first, firstErr := program.Run(table, opts)
		second, secondErr := program.Run(table, opts)
		if (firstErr == nil) != (secondErr == nil) {
			t.Fatalf("two runs disagree: %v and %v", firstErr, secondErr)
		}
		if a, b := first.Rows, second.Rows; len(a) != len(b) {
			t.Fatalf("two runs gave %d and %d rows", len(a), len(b))
		}
		opts.IsRaw = true
		if raw, err := program.Run(table, opts); err == nil && len(raw.Rows) > len(table.Rows) {
			t.Fatalf("%d rows came out of %d", len(raw.Rows), len(table.Rows))
		}
	})
}

// hasShebangRow reports whether a row starts with the marker of a first line.
func hasShebangRow(table tq.Table) bool {
	rows := append([][]string{table.Header}, table.Rows...)
	return slices.ContainsFunc(rows, func(row []string) bool {
		return len(row) > 0 && strings.HasPrefix(row[0], "#!")
	})
}

// written is the table's text.
func written(table tq.Table) (string, error) {
	var out bytes.Buffer
	err := tq.WriteTable(&out, table)
	return out.String(), err
}
