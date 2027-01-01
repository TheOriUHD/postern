package provider

// OutgoingError marks a failure of the outgoing (SMTP) server in a connection
// check, so the message about it names that server and not the incoming one.
type OutgoingError struct{ Err error }

func (e *OutgoingError) Error() string { return e.Err.Error() }
func (e *OutgoingError) Unwrap() error { return e.Err }
