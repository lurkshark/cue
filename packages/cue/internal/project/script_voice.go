package project

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/lurkshark/cue/packages/mix"
)

const (
	voiceSamplePrefix    = "voice-samples:"
	voiceReferencePrefix = "voice-reference:"
	scriptVoiceSchema    = `
CREATE TABLE IF NOT EXISTS voice_script_samples (
	position INTEGER PRIMARY KEY,
	voice_id TEXT NOT NULL,
	revision TEXT NOT NULL REFERENCES content_revisions(revision),
	label TEXT NOT NULL,
	source_path BLOB NOT NULL,
	source_digest TEXT NOT NULL,
	format TEXT NOT NULL CHECK (format IN ('wav', 'mp3'))
) STRICT;
CREATE INDEX IF NOT EXISTS voice_script_samples_by_voice ON voice_script_samples (voice_id, position);
CREATE TABLE IF NOT EXISTS voice_generation_details (
	event INTEGER PRIMARY KEY REFERENCES voice_generation_events(position),
	permission_reason TEXT NOT NULL,
	source_format TEXT NOT NULL CHECK (source_format IN ('wav', 'mp3'))
) STRICT;`
)

var (
	ErrVoiceSampleLabel           = errors.New("invalid listening sample label")
	ErrUnusedGenerationPermission = errors.New("unused generation permission")
)

type stagedVoiceSample struct {
	Voice     string
	Label     string
	Asset     audioAsset
	Path      string
	Existing  bool
	Withdrawn bool
}

type stagedGenerationEdit struct {
	Grant      GenerationReference
	Withdrawal GenerationReference
	Reason     string
	Renewal    bool `json:",omitempty"`
}

func voiceSampleAsset(voice, digest, format string) audioAsset {
	return audioAsset{Ref: VoicePrefix + voice, Digest: digest, Format: format, VoiceMedia: ListeningPurpose}
}

func generationAsset(voice string, ref GenerationReference) audioAsset {
	return audioAsset{Ref: VoicePrefix + voice, Digest: ref.Digest, Format: "wav", VoiceMedia: GenerationPurpose}
}

func (r *ChangeRun) VoiceSamples(voice string, base bool) ([]ListeningSample, error) {
	if _, err := r.Voice(voice, base, true); err != nil {
		return nil, err
	}
	if err := r.observe(voiceSamplePrefix + voice); err != nil {
		return nil, err
	}
	samples, err := r.base.tx.listeningSamples(voice)
	if err != nil || base {
		return samples, err
	}
	return r.appendVoiceSamples(voice, samples), nil
}

func (r *ChangeRun) appendVoiceSamples(voice string, samples []ListeningSample) []ListeningSample {
	for _, sample := range r.voiceSamples {
		if sample.Voice == voice {
			samples = append(samples, ListeningSample{Label: sample.Label, SourcePath: sample.Path, SourceDigest: sample.Asset.Digest, format: sample.Asset.Format})
		}
	}
	return samples
}

func (r *ChangeRun) VoiceSampleAudio(ctx context.Context, voice string, sample ListeningSample, base bool) (ScriptAudio, error) {
	return r.storedAudio(ctx, voiceSampleAsset(voice, sample.SourceDigest, sample.format), AudioOrigin{Kind: "sample"}, base)
}

func (r *ChangeRun) AddVoiceSample(ctx context.Context, voice string, audio ScriptAudio, label string, work *AudioWork) error {
	if !utf8.ValidString(label) || strings.TrimSpace(label) == "" {
		return sceneProblem(ErrVoiceSampleLabel, VoicePrefix+voice, "supply a nonblank UTF-8 label")
	}
	if _, err := r.Voice(voice, false, true); err != nil {
		return err
	}
	asset, err := r.stageVoiceSample(ctx, voice, audio, work)
	if err != nil {
		return err
	}
	retained, err := r.base.tx.listeningSamples(voice)
	if err != nil {
		return err
	}
	if slices.ContainsFunc(retained, func(sample ListeningSample) bool {
		return sample.SourceDigest == asset.Digest && sample.format == asset.Format
	}) {
		repair, err := r.needsAudioRepair(ctx, asset)
		if err != nil {
			return err
		}
		if repair {
			r.keepAudioRepair(asset, "")
			return nil
		}
	} else if err := r.repairSharedAudio(ctx, asset); err != nil {
		return err
	}
	r.voiceSamples = append(r.voiceSamples, stagedVoiceSample{Voice: voice, Label: label, Asset: asset, Path: audio.Origin.Path})
	return nil
}

// Freeze original bytes before preparing a reference, so both digests
// describe the same input even if a named file is edited during preview.
func (r *ChangeRun) stageVoiceSample(ctx context.Context, voice string, audio ScriptAudio, work *AudioWork) (audioAsset, error) {
	subject := VoicePrefix + voice
	if audio.Source == nil {
		facts, stage, err := r.materializeAudio(ctx, subject, audio, false, false, work)
		if err != nil {
			return audioAsset{}, err
		}
		asset := voiceSampleAsset(voice, facts.Digest, facts.Format)
		r.keepAudioStage(asset, stage)
		return asset, nil
	}

	asset := voiceSampleAsset(voice, audio.Facts.Digest, audio.Facts.Format)
	stage := "voice-original-stage-" + rand.Text()
	err := r.storage.stageMedia(stage, func(output *os.File) error {
		input, size, err := audio.Source.Open()
		if err != nil {
			return err
		}
		defer input.Close()
		hash := sha256.New()
		reader := programCheckedReader{io.NewSectionReader(input, 0, size), ctx.Err}
		if _, err := io.Copy(io.MultiWriter(output, hash), reader); err != nil {
			return err
		}
		if fmt.Sprintf("%x", hash.Sum(nil)) != asset.Digest {
			return errors.New("input bytes changed after opening the recording")
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		return output.Chmod(0o600)
	})
	if err != nil {
		if ctx.Err() != nil {
			return audioAsset{}, ctx.Err()
		}
		return audioAsset{}, sceneProblem(ErrStaleAudio, subject, err.Error())
	}
	r.keepAudioStage(asset, stage)
	return asset, nil
}

func (r *ChangeRun) VoiceGenerationReference(voice string, base bool) (*GenerationReference, error) {
	if _, err := r.Voice(voice, base, true); err != nil {
		return nil, err
	}
	if err := r.observe(voiceReferencePrefix + voice); err != nil {
		return nil, err
	}
	if edit, ok := r.voiceGeneration[voice]; ok && !base {
		if edit.Grant.Digest == "" {
			return nil, nil
		}
		return &edit.Grant, nil
	}
	return r.base.tx.activeGenerationReference(voice)
}

func (r *ChangeRun) SetVoiceGenerationReference(ctx context.Context, voice string, audio ScriptAudio, work *AudioWork) error {
	if _, err := r.Voice(voice, false, true); err != nil {
		return err
	}
	subject := VoicePrefix + voice
	if audio.Source == nil {
		return sceneProblem(ErrInvalidGenerationReference, subject, "choose an entire WAV or MP3 file or a retained take")
	}
	rate, frames := audio.Facts.SampleRate, audio.Facts.Frames
	if rate <= 0 || frames < 2*rate || frames > 30*rate {
		return sceneProblem(ErrReferenceDuration, subject, "choose a whole recording between 2 and 30 seconds")
	}
	asset, err := r.stageVoiceSample(ctx, voice, audio, work)
	if err != nil {
		return err
	}
	source := r.storage.scriptAudioSource(asset, r.audioStages[asset.name()])
	_, frozen, err := mix.Open(source, mix.OpenOptions{Context: ctx})
	if err != nil {
		return sceneProblem(ErrStaleAudio, subject, err.Error())
	}
	facts, stage, err := r.materializeAudio(ctx, subject, ScriptAudio{Value: frozen}, false, true, work)
	if err != nil {
		return err
	}
	ref := GenerationReference{
		SourcePath: audio.Origin.Path, SourceTake: audio.Origin.Take, SourceFormat: asset.Format,
		SourceDigest: asset.Digest, Digest: facts.Digest, DurationMS: audio.Facts.DurationMS,
	}
	prepared := generationAsset(voice, ref)
	r.keepAudioStage(prepared, stage)
	current, err := r.base.tx.activeGenerationReference(voice)
	if err != nil {
		return err
	}
	edit, changed := r.voiceGeneration[voice]
	sameRecording := current != nil && current.SourceDigest == ref.SourceDigest && current.Digest == ref.Digest
	edit.Renewal = sameRecording && !current.Permitted && edit.Withdrawal.Digest == ""
	if !changed && sameRecording {
		var repaired bool
		assets := []audioAsset{prepared}
		if current.SourceFormat == asset.Format {
			assets = append(assets, asset)
		}
		for _, stored := range assets {
			repair, err := r.needsAudioRepair(ctx, stored)
			if err != nil {
				return err
			}
			if repair {
				r.keepAudioRepair(stored, "")
				repaired = true
			}
		}
		if repaired && !edit.Renewal {
			return nil
		}
	}
	if err := r.repairSharedAudio(ctx, asset); err != nil {
		return err
	}
	if err := r.repairSharedAudio(ctx, prepared); err != nil {
		return err
	}
	if r.voiceGeneration == nil {
		r.voiceGeneration = make(map[string]stagedGenerationEdit)
	}
	if edit.Renewal && current.SourceFormat == ref.SourceFormat {
		ref = *current
	}
	edit.Grant = ref
	r.voiceGeneration[voice] = edit
	return nil
}

func (r *ChangeRun) ClearVoiceGenerationReference(voice, reason string) error {
	if strings.TrimSpace(reason) == "" || !utf8.ValidString(reason) {
		return sceneProblem(ErrReferenceReason, VoicePrefix+voice, "supply a reason for withdrawing permission")
	}
	current, err := r.VoiceGenerationReference(voice, false)
	if err != nil {
		return err
	}
	if current == nil {
		return sceneProblem(ErrNoGenerationBinding, VoicePrefix+voice, "there is no generation reference to clear")
	}
	if err := r.keepWithdrawnSample(voice, *current); err != nil {
		return err
	}
	committed, err := r.base.tx.activeGenerationReference(voice)
	if err != nil {
		return err
	}
	if committed == nil {
		delete(r.voiceGeneration, voice)
		return nil
	}
	if err := r.keepWithdrawnSample(voice, *committed); err != nil {
		return err
	}
	if r.voiceGeneration == nil {
		r.voiceGeneration = make(map[string]stagedGenerationEdit)
	}
	if previous := r.voiceGeneration[voice]; previous.Reason != "" {
		reason = previous.Reason
	}
	r.voiceGeneration[voice] = stagedGenerationEdit{Withdrawal: *committed, Reason: reason}
	return nil
}

func (r *ChangeRun) keepWithdrawnSample(voice string, ref GenerationReference) error {
	if ref.SourceFormat == "" {
		return nil // Older bindings did not retain a separately addressable original.
	}
	samples, err := r.VoiceSamples(voice, false)
	if err != nil {
		return err
	}
	if slices.ContainsFunc(samples, func(sample ListeningSample) bool { return sample.SourceDigest == ref.SourceDigest }) {
		return nil
	}
	label := "Withdrawn generation reference"
	if ref.SourcePath != "" {
		label += ": " + filepath.Base(ref.SourcePath)
	}
	asset := voiceSampleAsset(voice, ref.SourceDigest, ref.SourceFormat)
	r.voiceSamples = append(r.voiceSamples, stagedVoiceSample{Voice: voice, Label: label,
		Asset: asset, Path: ref.SourcePath, Existing: r.audioStages[asset.name()] == "", Withdrawn: true})
	return nil
}

func (c *catalogTx) voiceMediaVersion(ref string) (string, error) {
	voice, sample := strings.CutPrefix(ref, voiceSamplePrefix)
	if sample {
		if c == nil || !c.hasVoiceSamples {
			return "0", nil
		}
		query := `SELECT count(*) FROM voice_listening_samples WHERE voice_id = ?`
		args := []any{voice}
		scripted, err := c.hasTable("voice_script_samples")
		if err != nil {
			return "", err
		}
		if scripted {
			query = `SELECT (SELECT count(*) FROM voice_listening_samples WHERE voice_id = ?)
				+ (SELECT count(*) FROM voice_script_samples WHERE voice_id = ?)`
			args = append(args, voice)
		}
		var count int64
		err = c.QueryRow(query, args...).Scan(&count)
		return strconv.FormatInt(count, 10), err
	}
	return c.generationReferenceVersion(strings.TrimPrefix(ref, voiceReferencePrefix), false)
}

func (c *catalogTx) generationReferenceVersion(voice string, recordingOnly bool) (string, error) {
	if c == nil || !c.hasVoiceSamples {
		return "", nil
	}
	query := `SELECT e.revision FROM voice_generation_events e`
	if recordingOnly {
		scoped, err := c.hasTable("voice_generation_scope")
		if err != nil {
			return "", err
		}
		if scoped {
			query = `SELECT coalesce(s.reference_revision, e.revision) FROM voice_generation_events e
				LEFT JOIN voice_generation_scope s ON s.event = e.position`
		}
	}
	var revision string
	err := c.QueryRow(query+" WHERE e.voice_id = ? ORDER BY e.position DESC LIMIT 1", voice).Scan(&revision)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	return revision, err
}

func (e savedEdits) permissionVoices() []string {
	var voices []string
	for _, voice := range slices.Sorted(maps.Keys(e.VoiceGeneration)) {
		if e.VoiceGeneration[voice].Grant.Digest != "" {
			voices = append(voices, voice)
		}
	}
	return voices
}

func (e savedEdits) checkGenerationPermissions(permissions map[string]bool) error {
	voices := e.permissionVoices()
	for _, voice := range voices {
		if !permissions[voice] {
			return generationPermissionRequired(VoicePrefix+voice, "this recording")
		}
	}
	for _, voice := range slices.Sorted(maps.Keys(permissions)) {
		if !slices.Contains(voices, voice) {
			return sceneProblem(ErrUnusedGenerationPermission, VoicePrefix+voice, "this change does not set a reference for this voice")
		}
	}
	return nil
}

func (e savedEdits) writeVoiceAudio(tx *catalogTx, revision, reason string) error {
	if len(e.VoiceSamples)+len(e.VoiceGeneration) == 0 {
		return nil
	}
	if err := tx.ensureVoiceSamples(); err != nil {
		return err
	}
	if _, err := tx.Exec(scriptVoiceSchema); err != nil {
		return err
	}
	for _, sample := range e.VoiceSamples {
		if _, err := tx.Exec(`INSERT INTO voice_script_samples
			(voice_id, revision, label, source_path, source_digest, format) VALUES (?, ?, ?, ?, ?, ?)`,
			sample.Voice, revision, sample.Label, []byte(sample.Path), sample.Asset.Digest, sample.Asset.Format); err != nil {
			return err
		}
	}
	for _, voice := range slices.Sorted(maps.Keys(e.VoiceGeneration)) {
		edit := e.VoiceGeneration[voice]
		if edit.Withdrawal.Digest != "" {
			if err := tx.insertGenerationEvent(voice, revision, edit.Withdrawal, edit.Reason); err != nil {
				return err
			}
		}
		if edit.Grant.Digest != "" {
			var referenceRevision string
			if edit.Renewal {
				var err error
				referenceRevision, err = tx.generationReferenceVersion(voice, true)
				if err != nil {
					return err
				}
			}
			if err := tx.insertGenerationEvent(voice, revision, edit.Grant, ""); err != nil {
				return err
			}
			if edit.Renewal {
				if _, err := tx.Exec(`INSERT INTO voice_generation_scope (event, reference_revision)
					VALUES (last_insert_rowid(), ?)`, referenceRevision); err != nil {
					return err
				}
			}
			if _, err := tx.Exec(`INSERT INTO voice_generation_details (event, permission_reason, source_format)
				VALUES (last_insert_rowid(), ?, ?)`, reason, edit.Grant.SourceFormat); err != nil {
				return err
			}
		}
	}
	return nil
}
