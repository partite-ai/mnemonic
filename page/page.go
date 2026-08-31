// Package page holds what every list of records takes and returns.
//
// A list reads one page at a time. It takes where to start, how many records to
// read, what to order them by and which way, and text to search for. It returns
// the records, the cursor that reads the page after them, and whether a page
// follows at all.
//
// A cursor names one place in one list. A store writes it from the values that
// the list is ordered by, so a cursor passed to a list that asks for something
// else reads from a place in that other list, which is rarely what a caller
// means.
package page

// An Order is the direction that a list reads its records in.
type Order int

const (
	// Ascending reads from the lowest value up, which is the zero Order.
	Ascending Order = iota

	// Descending reads from the highest value down.
	Descending
)

// Parameters are what a list takes. The zero Parameters reads the first page of
// every record, in the order that the sort of its zero value gives.
//
// S is the set of things one kind of record can be ordered by, such as
// [github.com/partite-ai/mnemonic/store.ScopeSort].
type Parameters[S any] struct {
	// Cursor is where the page starts: the cursor that the page before it
	// ended on. An empty Cursor starts at the first record.
	Cursor string

	// Limit is how many records the page holds at most. A store reads a limit
	// of its own when Limit is zero or less.
	Limit int

	// Sort is what the records are ordered by, and Order is which way. A store
	// orders by something unique, so one cursor names one record and a page
	// neither repeats a record nor passes one over.
	Sort  S
	Order Order

	// Search is text to match against the record. Each kind of record states
	// which of its fields a search reads, and an empty Search matches every
	// record.
	Search string
}

// A Set is one page of records.
type Set[T any] struct {
	// Records are the records of this page, in the order the list read them.
	Records []T

	// Cursor is where this page ends, which is what the page after it starts
	// from. It is empty for a page that holds no records.
	Cursor string

	// Last is true when no page follows this one.
	Last bool
}
