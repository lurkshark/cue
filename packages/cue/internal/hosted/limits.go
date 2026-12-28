package hosted

import (
	"encoding/json"
	"fmt"
	"time"
)

type Limits struct {
	ProgramBytes  int `json:"program_bytes"`
	ArgumentBytes int `json:"argument_bytes"`
	Steps         int `json:"steps"`
	ResultBytes   int `json:"result_bytes"`
	TimeMS        int `json:"time_ms"`
	MemoryBytes   int `json:"memory_bytes"`
	DecodedFrames int `json:"decoded_frames"`
	ScratchBytes  int `json:"scratch_bytes"`
	AudioFrames   int `json:"audio_frames"`
}

// SnapshotBytes limits the total JSON captured for an invocation, including
// the rows that will be served through continuations.
const SnapshotBytes = 16 << 20

const ResultNesting = 128

const MaxAuditionFrames = 48_000 * 120

func EffectiveLimits(config string) Limits {
	limits := Limits{
		ProgramBytes:  1 << 20,
		ArgumentBytes: 64 << 10,
		Steps:         4_000_000,
		ResultBytes:   1 << 20,
		TimeMS:        15_000,
		MemoryBytes:   512 << 20,
		DecodedFrames: 16_000_000,
		ScratchBytes:  128 << 20,
		AudioFrames:   MaxAuditionFrames,
	}
	var overrides map[string]json.RawMessage
	if json.Unmarshal([]byte(config), &overrides) != nil {
		return limits
	}
	lower := func(name string, limit *int) {
		var value int
		if json.Unmarshal(overrides[name], &value) == nil && value > 0 && value < *limit {
			*limit = value
		}
	}
	lower("program_bytes", &limits.ProgramBytes)
	lower("argument_bytes", &limits.ArgumentBytes)
	lower("steps", &limits.Steps)
	lower("result_bytes", &limits.ResultBytes)
	lower("time_ms", &limits.TimeMS)
	lower("memory_bytes", &limits.MemoryBytes)
	lower("decoded_frames", &limits.DecodedFrames)
	lower("scratch_bytes", &limits.ScratchBytes)
	lower("audio_frames", &limits.AudioFrames)
	return limits
}

type LimitError string

func (e LimitError) Error() string {
	return fmt.Sprintf("The hosted %s limit was exceeded.", string(e))
}

const TimeLimit LimitError = "time_ms"

const MemoryLimit LimitError = "memory_bytes"

func CheckDeadline(deadline time.Time) error {
	if !time.Now().Before(deadline) {
		return TimeLimit
	}
	return nil
}
