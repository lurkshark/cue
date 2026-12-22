package project

import (
	"errors"
	"math"

	"github.com/lurkshark/cue/packages/cue/internal/media"
)

var (
	ErrInvalidMasterProfile = errors.New("invalid master profile")
	ErrMasterPeakLimit      = errors.New("master exceeds the requested peak ceiling")
)

type MasterProfile struct {
	GainDB        float64 `json:"gain_db"`
	PeakLimitDBFS float64 `json:"peak_limit_dbfs"`
}

type MasterMeasurements struct {
	MasterProfile
	PrePeak  float64 `json:"pre_peak"`
	PostPeak float64 `json:"post_peak"`
}

func InvalidMasterProfile(detail string) error {
	return sceneProblem(ErrInvalidMasterProfile, "program", detail)
}

func (profile MasterProfile) levels() (gain, ceiling float64, err error) {
	gain = math.Pow(10, profile.GainDB/20)
	if math.IsNaN(profile.GainDB) || math.IsInf(profile.GainDB, 0) || math.IsInf(gain, 0) {
		return 0, 0, InvalidMasterProfile("gain_db must be finite and produce a finite gain multiplier")
	}
	if math.IsNaN(profile.PeakLimitDBFS) || math.IsInf(profile.PeakLimitDBFS, 0) || profile.PeakLimitDBFS > 0 {
		return 0, 0, InvalidMasterProfile("peak_limit_dbfs must be finite and at most 0")
	}
	return gain, math.Pow(10, profile.PeakLimitDBFS/20), nil
}

func masterSignalError(err error) error {
	switch {
	case errors.Is(err, media.ErrMasterOverload):
		return sceneProblem(ErrMixOverload, "program", err.Error())
	case errors.Is(err, media.ErrMasterCeiling):
		return sceneProblem(ErrMasterPeakLimit, "program", err.Error())
	default:
		return err
	}
}

func (v *Inspection) MasterProgramAudio(profile MasterProfile, load MixAudioLoader, reserve func(int64) error, check func() error) (media.Audio, error) {
	gain, ceiling, err := profile.levels()
	if err != nil {
		return media.Audio{}, err
	}
	audio, err := v.ProgramAudio(nil, load, reserve, check)
	if err != nil {
		return media.Audio{}, err
	}
	mastered, err := audio.Master(gain, ceiling, reserve, check)
	return mastered, masterSignalError(err)
}
