package project

import (
	"bytes"
	"errors"
	"io"
	"math"

	"github.com/lurkshark/cue/packages/cue/internal/media"
)

var (
	ErrInvalidMasterProfile = errors.New("invalid master profile")
	ErrMasterPeakLimit      = errors.New("master exceeds the requested peak ceiling")
	ErrLoudnessUnreachable  = errors.New("loudness target is unreachable")
)

type MasterProfile struct {
	GainDB         float64  `json:"gain_db"`
	PeakLimitDBFS  float64  `json:"peak_limit_dbfs"`
	LoudnessLUFS   *float64 `json:"loudness_lufs,omitempty"`
	TruePeakDBTP   *float64 `json:"true_peak_dbtp,omitempty"`
	MaxReductionDB *float64 `json:"max_reduction_db,omitempty"`

	explicitGain bool
	explicitPeak bool
}

type MasterMeasurements struct {
	MasterProfile
	PrePeak  float64 `json:"pre_peak"`
	PostPeak float64 `json:"post_peak"`
}

func InvalidMasterProfile(detail string) error {
	return sceneProblem(ErrInvalidMasterProfile, "program", detail)
}

func (profile *MasterProfile) Set(name string, value float64) error {
	value += 0 // Canonicalize signed zero before hashing the settings.
	switch name {
	case "gain_db":
		profile.GainDB, profile.explicitGain = value, true
	case "peak_limit_dbfs":
		profile.PeakLimitDBFS, profile.explicitPeak = value, true
	case "loudness_lufs":
		profile.LoudnessLUFS = &value
	case "true_peak_dbtp":
		profile.TruePeakDBTP = &value
	default:
		return InvalidMasterProfile("use gain_db, peak_limit_dbfs, loudness_lufs, or true_peak_dbtp in the master profile")
	}
	return nil
}

func (profile MasterProfile) validated() (MasterProfile, error) {
	if profile.LoudnessLUFS != nil {
		if profile.explicitGain || profile.explicitPeak {
			return MasterProfile{}, InvalidMasterProfile("loudness ranges from -40 to -5 LUFS and cannot be combined with gain_db or peak. Gain_db must produce a finite linear multiplier")
		}
		if target := *profile.LoudnessLUFS; !(target >= -40 && target <= -5) {
			return MasterProfile{}, InvalidMasterProfile("loudness must be between -40 and -5 LUFS")
		}
		if profile.TruePeakDBTP == nil {
			profile.TruePeakDBTP = new(-1.0)
		}
		if ceiling := *profile.TruePeakDBTP; !(ceiling >= -9 && ceiling <= 0) {
			return MasterProfile{}, InvalidMasterProfile("true_peak must be between -9 and 0 dBTP")
		}
		return profile, nil
	}
	if profile.TruePeakDBTP != nil {
		return MasterProfile{}, InvalidMasterProfile("true_peak ranges from -9 to 0 dBTP and requires loudness between -40 and -5 LUFS")
	}
	gain, _ := profile.levels()
	if math.IsNaN(profile.GainDB) || math.IsInf(profile.GainDB, 0) || math.IsInf(gain, 0) {
		return MasterProfile{}, InvalidMasterProfile("gain_db must be finite and produce a finite linear multiplier")
	}
	if math.IsNaN(profile.PeakLimitDBFS) || math.IsInf(profile.PeakLimitDBFS, 0) || profile.PeakLimitDBFS > 0 {
		return MasterProfile{}, InvalidMasterProfile("peak must be finite and at most 0 dBFS")
	}
	return profile, nil
}

func (profile MasterProfile) levels() (gain, ceiling float64) {
	return math.Pow(10, profile.GainDB/20), math.Pow(10, profile.PeakLimitDBFS/20)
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
	profile, err := profile.validated()
	if err != nil {
		return media.Audio{}, err
	}
	audio, err := v.ProgramAudio(nil, load, reserve, check)
	if err != nil {
		return media.Audio{}, err
	}
	if profile.LoudnessLUFS != nil {
		return masterWorkingLoudness(audio, profile, reserve, check)
	}
	gain, ceiling := profile.levels()
	mastered, err := audio.Master(gain, ceiling, reserve, check)
	return mastered, masterSignalError(err)
}

func masterWorkingLoudness(audio media.Audio, profile MasterProfile, reserve func(int64) error, check func() error) (media.Audio, error) {
	pcmBytes := audio.Frames() * media.StereoFrameBytes
	// ProgramAudio owns the assembled PCM. The mastered value keeps its
	// metadata, with freshly encoded PCM taking the place of the input.
	defer reserve(-pcmBytes)
	var pcm *bytes.Buffer
	keepOutput := false
	defer func() {
		if pcm != nil && !keepOutput {
			reserve(-pcmBytes)
		}
	}()
	newOutput := func() (io.Writer, error) {
		if pcm == nil {
			if err := reserve(pcmBytes); err != nil {
				return nil, err
			}
			pcm = bytes.NewBuffer(make([]byte, 0, pcmBytes))
		}
		pcm.Reset()
		return pcm, nil
	}
	if _, err := masterLoudnessPCM(audio.PCMReader(), newOutput, audio.Frames(), profile, reserve, check); err != nil {
		return media.Audio{}, err
	}
	mastered, err := audio.WithMasterPCM(pcm.Bytes(), check)
	keepOutput = err == nil
	return mastered, err
}
