package postgres

import (
	"os"
	"testing"
)

// This test fails on purpose, to check that CI reports a failure. It fails only
// in the pg_textsearch run, so every step of the workflow before that one runs.
func TestCIReportsAFailure(t *testing.T) {
	if os.Getenv(TestPgTextSearch) == "" {
		t.Skip("fails only in the pg_textsearch run")
	}
	t.Fatal("this test fails on purpose")
}
