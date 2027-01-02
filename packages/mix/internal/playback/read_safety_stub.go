package playback

import "errors"

// ErrTooComplex is declared here for use by the read-safety evals.
var ErrTooComplex = errors.New("audio read exceeds the working-memory limit")
