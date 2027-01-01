package sandbox

import "time"

func DefaultLimits() Limits {
	return Limits{
		SourceBytes: 1 << 20,
		Steps:       4_000_000,
		Time:        15 * time.Second,
		MemoryBytes: 512 << 20,
	}
}

func (limits Limits) withDefaults() Limits {
	defaults := DefaultLimits()
	if limits.SourceBytes == 0 {
		limits.SourceBytes = defaults.SourceBytes
	}
	if limits.Steps == 0 {
		limits.Steps = defaults.Steps
	}
	if limits.Time == 0 {
		limits.Time = defaults.Time
	}
	if limits.MemoryBytes == 0 {
		limits.MemoryBytes = defaults.MemoryBytes
	}
	return limits
}
