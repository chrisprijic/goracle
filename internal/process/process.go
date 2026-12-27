// Package process locks files and detaches commands, so that one goracle
// process can tell whether another still runs. Its lock ends with the process
// that holds it, however that ends, where a process ID can pass to another
// program.
package process

import "errors"

// ErrUnsupported is what a platform without file locks gives.
var ErrUnsupported = errors.New("this platform has no file locks")
