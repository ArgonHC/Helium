//go:build !unix

package main

import "errors"

// reexec is not available here; the supervisor restarts the server.
func reexec() error {
	return errors.New("restarting in place is not supported on this platform")
}
