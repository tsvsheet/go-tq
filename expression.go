package tq

// Expression is one tq expression in tsvsheet formula syntax (the pipe sugar
// excluded — `|` belongs to stages), as it appears in a program.
// A builder expression is validated at Run's plan step (ErrSyntax).
type Expression string
