package atomics

import (
	"errors"

	"k8s.io/client-go/util/exec"
)

// exitCode returns the process exit code carried by a Kubernetes exec error, if any.
func exitCode(err error) (int, bool) {
	var ce exec.CodeExitError
	if errors.As(err, &ce) {
		return ce.Code, true
	}
	return 0, false
}
