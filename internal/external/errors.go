package external

import "errors"

var (
	ErrNotFound     = errors.New("external record not found")
	ErrSubmitFailed = errors.New("external submit failed")
	ErrQueryFailed  = errors.New("external query failed")
)
