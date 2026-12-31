package recording

import (
	"time"

	"github.com/lurkshark/cue/packages/providers"
)

const (
	Integrated = "integrated"
	Layered    = "layered"

	SeedScene = "seed-scene"
	Drama     = "drama"
	SeedSound = "seed-sound"

	Dialogue = "dialogue"
	Effect   = "sfx"
	Ambience = "ambience"
	Pause    = "pause"
	Music    = "music"

	PerformanceJob = "performance"

	DurationBasis  = "duration"
	UTF8BytesBasis = "utf8_bytes"

	MissingGenerationClip  = "MISSING_GENERATION_CLIP"
	MissingProviderVoiceID = "MISSING_PROVIDER_VOICE_ID"
	VoiceLimitExceeded     = "VOICE_LIMIT_EXCEEDED"
	InvalidDirection       = "INVALID_DIRECTION"
)

type Scene struct {
	ID       string
	Beat     string
	Notes    string
	Location string
	Exterior *bool
	Cues     []Cue
}

type Cue struct {
	ID          string
	Kind        string
	Voice       string
	Text        string
	Delivery    string
	Description string
	DurationMS  int64
	StartMS     *int64
}

type Voice struct {
	ID              string
	Name            string
	Direction       string
	ProviderVoiceID string
	Generation      *Clip
}

type Clip struct {
	WAV      []byte
	Digest   string
	Duration time.Duration
}

type Strategy struct {
	ID                    string `json:"id,omitempty"`
	Version               int    `json:"version"`
	Layout                string `json:"layout"`
	CostBasis             string `json:"cost_basis,omitempty"`
	ReferenceRequirements string `json:"reference_requirements,omitempty"`
	Limitations           string `json:"limitations,omitempty"`
	Guidance              string `json:"guidance"`
	Performance           Route  `json:"performance"`
	SFX                   *Route `json:"sfx,omitempty"`
	Ambience              *Route `json:"ambience,omitempty"`
}

type Route struct {
	Adapter  string `json:"adapter"`
	Provider string `json:"via"`
	Model    string `json:"model"`
	Supplier string `json:"supplier"`
	Template string `json:"template"`
}

type StrategyError struct {
	Field   string
	Message string
}

type Request struct {
	Job        string
	Provider   string
	Model      string
	Supplier   string
	Prompt     string
	Turns      []providers.Turn
	References []Reference
	Digest     string
	Estimate   *Estimate
	Blockers   []Blocker
}

type Reference struct {
	Slot  string
	Voice string
	Clip
}

type Estimate struct {
	Micros     int64
	Basis      string
	DurationMS int64
	UTF8Bytes  int64
}

type Blocker struct {
	Code    string
	Subject string
	Message string
	Limit   int
	Count   int
	Voices  []string
}

type LineMode string

const (
	Audition LineMode = "audition"
	LineTest LineMode = "test-line"
)
