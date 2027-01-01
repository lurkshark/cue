package scripthost

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/lurkshark/cue/packages/script"
)

type Limits struct {
	AudioFrames   int64 `json:"audio_frames"`
	ProgramBytes  int64 `json:"program_bytes"`
	Libraries     int64 `json:"libraries"`
	LibraryBytes  int64 `json:"library_bytes"`
	LibraryDepth  int64 `json:"library_depth"`
	FileBytes     int64 `json:"file_bytes"`
	ArgumentBytes int64 `json:"argument_bytes"`
	Steps         int64 `json:"steps"`
	ResultBytes   int64 `json:"result_bytes"`
	TimeMS        int64 `json:"time_ms"`
	MemoryBytes   int64 `json:"memory_bytes"`
}

type Limit string

const (
	ProgramLimit  Limit = "program_bytes"
	FileLimit     Limit = "file_bytes"
	ArgumentLimit Limit = "argument_bytes"
	ResultLimit   Limit = "result_bytes"
	libraryCount  Limit = "libraries"
	libraryBytes  Limit = "library_bytes"
	libraryDepth  Limit = "library_depth"
)

func (l Limit) Error() string { return string(l) + " limit exceeded" }

type AudioLimit struct{ Scene string }

type MasteringLimit struct{ Err error }

func (e *MasteringLimit) Error() string { return e.Err.Error() }
func (e *MasteringLimit) Unwrap() error { return e.Err }

func (e *AudioLimit) Error() string { return e.Unwrap().Error() }
func (e *AudioLimit) Unwrap() error { return Limit("audio_frames") }

func ReadLimits(setting string) (Limits, error) {
	engine := script.DefaultLimits()
	limits := Limits{
		AudioFrames:  48000 * 60,
		ProgramBytes: int64(engine.SourceBytes), ArgumentBytes: 1 << 20, FileBytes: 16 << 20, Steps: int64(engine.Steps),
		ResultBytes: 1 << 20, TimeMS: engine.Time.Milliseconds(), MemoryBytes: engine.MemoryBytes,
		Libraries: 16, LibraryBytes: 256 << 10, LibraryDepth: 128,
	}
	if strings.TrimSpace(setting) == "" {
		return limits, nil
	}
	var configured map[string]int64
	if err := json.Unmarshal([]byte(setting), &configured); err != nil || configured == nil {
		return Limits{}, fmt.Errorf("CUE_HOST_LIMITS must be a JSON object of positive integer limits")
	}
	ceilings := map[string]*int64{
		"audio_frames":  &limits.AudioFrames,
		"program_bytes": &limits.ProgramBytes, "argument_bytes": &limits.ArgumentBytes, "steps": &limits.Steps,
		"result_bytes": &limits.ResultBytes, "file_bytes": &limits.FileBytes, "time_ms": &limits.TimeMS, "memory_bytes": &limits.MemoryBytes,
		"libraries": &limits.Libraries, "library_bytes": &limits.LibraryBytes, "library_depth": &limits.LibraryDepth,
	}
	for name, size := range configured {
		ceiling, known := ceilings[name]
		if !known || size <= 0 {
			return Limits{}, fmt.Errorf("CUE_HOST_LIMITS has an unknown limit or an invalid value for %q", name)
		}
		*ceiling = min(size, *ceiling)
	}
	return limits, nil
}

func (l Limits) engine() script.Limits {
	return script.Limits{
		SourceBytes: int(l.ProgramBytes), Steps: uint64(l.Steps),
		Time: time.Duration(l.TimeMS) * time.Millisecond, MemoryBytes: l.MemoryBytes,
	}
}

func (l Limits) CheckArguments(args ...string) error {
	remaining := l.ArgumentBytes
	for _, arg := range args {
		if int64(len(arg)) > remaining {
			return ArgumentLimit
		}
		remaining -= int64(len(arg))
	}
	return nil
}
