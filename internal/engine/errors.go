package engine

import "fmt"

// Kind says what went wrong, so each surface can answer in its own way.
type Kind int

const (
	Invalid  Kind = iota // the request can't be done as asked
	Denied               // policy said no
	NotFound             // the thing doesn't exist
)

// Error is a refusal a person or agent can act on.
type Error struct {
	Kind Kind
	Msg  string
}

func (e *Error) Error() string { return e.Msg }

func invalid(format string, args ...any) error {
	return &Error{Kind: Invalid, Msg: fmt.Sprintf(format, args...)}
}

func notFound(format string, args ...any) error {
	return &Error{Kind: NotFound, Msg: fmt.Sprintf(format, args...)}
}
