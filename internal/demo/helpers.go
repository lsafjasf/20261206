package demo

import (
	"encoding/json"
	"fmt"

	"tooltrace/internal/digest"
)

func mustDigest(content any) string {
	d, err := digest.Content(content)
	if err != nil {
		panic(err)
	}
	return d
}

func contentEqual(a, b any) (bool, error) {
	aj, err := json.Marshal(a)
	if err != nil {
		return false, err
	}
	bj, err := json.Marshal(b)
	if err != nil {
		return false, err
	}
	return string(aj) == string(bj), nil
}

// Failure describes one unsatisfied verification expectation.
type Failure struct {
	Name string
	Got  string
}

func (f Failure) Error() string {
	return fmt.Sprintf("%s: %s", f.Name, f.Got)
}
