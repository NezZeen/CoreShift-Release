package subscription

import (
	"errors"
	"log"
	"runtime/debug"

	"coreshift/engine/internal/node"
)

// errParserFailed is what an entry that crashed the parser is reported as:
// a bug of ours, but one bad line from a provider must never bring the
// service down, nor fail the rest of the subscription.
var errParserFailed = errors.New("could not be read (malformed entry)")

// rethrowPanics lets the fuzz tests see the panics the parsers recover.
var rethrowPanics bool

// logPanic records a recovered parser panic for the service log. The value
// and stack name the code that failed, never the entry, which carries
// credentials.
func logPanic(r any) {
	if rethrowPanics {
		panic(r)
	}
	log.Printf("subscription: recovered from a parser panic: %v\n%s", r, debug.Stack())
}

// safely runs one entry's parser and turns a panic into errParserFailed.
func safely(parse func() (node.Node, error)) (n node.Node, err error) {
	defer func() {
		if r := recover(); r != nil {
			logPanic(r)
			n, err = node.Node{}, errParserFailed
		}
	}()
	return parse()
}
