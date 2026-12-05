package index

import "fmt"

type lookupError struct{ msg string }

func (e lookupError) Error() string { return e.msg }

func unknownDeckError(deckID string) error {
	return lookupError{msg: fmt.Sprintf("unknown deck %q", deckID)}
}

func unknownVersionError(deckID, version string) error {
	return lookupError{msg: fmt.Sprintf("deck %q has no version %q", deckID, version)}
}
