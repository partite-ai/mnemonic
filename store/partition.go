package store

// A Partition is a hard logical boundary in a store, and the unit of
// multi-tenancy. No operation crosses one.
//
// A partition is a key and nothing else. The row that interns the key is
// written by the first write that names it, and no call declares one.
type Partition string

// A RecordCount is how many records one partition has: its active facts,
// its observations, and the chunks of its documents.
type RecordCount struct {
	Partition Partition
	Records   int64
}
