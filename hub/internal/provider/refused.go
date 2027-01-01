package provider

import "errors"

// RefusedError: the server answered and said no, without saying that it will
// always say no (IMAP "NO" without a response code, a JMAP serverFail). It is
// not an outage: repeating the call may work for a while, and operations on
// other messages are not affected by it.
type RefusedError struct{ Err error }

func (e *RefusedError) Error() string { return e.Err.Error() }
func (e *RefusedError) Unwrap() error { return e.Err }

// IsRefused reports whether err is (or wraps) a RefusedError.
func IsRefused(err error) bool {
	var re *RefusedError
	return errors.As(err, &re)
}

// ErrNotYet: an operation can't be carried out until the next sync has found
// its messages again (an IMAP folder was reset). Other operations can.
var ErrNotYet = errors.New("provider: waiting for the folder to be read again")
