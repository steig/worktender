// Package reportstatus owns the closed set of statuses a worker may report.
// It sits apart from the envelope in package main so the executor and the
// reconciler, which read reports but not their format, name the same values
// rather than spell them again.
package reportstatus

const (
	// Planned is a worker's report that it has a plan and has not finished.
	Planned = "planned"
	// Blocked is a worker's report that it cannot move without someone else.
	Blocked = "blocked"
	// Done is a worker's report that its work is finished.
	Done = "done"
)

// Alternation is the set joined with "|", the spelling a usage line and a
// regular expression both want.
const Alternation = Planned + "|" + Blocked + "|" + Done

// All is the set in the order a usage line lists it.
var All = []string{Planned, Blocked, Done}
