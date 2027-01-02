package project

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/lurkshark/cue/packages/cue/internal/media"
)

const programRenderSchema = `
CREATE TABLE IF NOT EXISTS program_renders (
	ref TEXT PRIMARY KEY,
	receipt TEXT NOT NULL
) STRICT;
CREATE TABLE IF NOT EXISTS latest_program_render (
	id INTEGER PRIMARY KEY CHECK (id = 1),
	receipt TEXT NOT NULL
) STRICT`

type ProgramRender struct {
	MixArtifactRef
	Manifest         ProgramManifest           `json:"manifest"`
	ChapterArtifacts map[string]MixArtifactRef `json:"chapter_artifacts"`
	Stale            *bool                     `json:"stale,omitempty"`
	Restored         []string                  `json:"-"`
}

type savedProgramRender struct {
	ProgramRender
	ExplicitPlan *ProgramPlan    `json:"explicit_plan,omitempty"`
	Inputs       string          `json:"inputs,omitempty"`
	Delivery     *deliveryInputs `json:"delivery_inputs,omitempty"`
	Arrangement  *ScriptProgram  `json:"arrangement,omitempty"`
}

// Every saved chapter is a section of the same finished PCM spool.
type programSpool struct {
	identity            Identity
	manifest            ProgramManifest
	pcm                 *os.File
	finished            io.ReaderAt
	deliveryFiles       []*os.File
	deliveryScratch     []*os.File
	measured            bool
	deliveryChapterKeys map[ReviewSpan]string
	check               func() error
	inputs              string
	delivery            *deliveryInputs
	cache               ProgramCacheStats
	arrangement         *ScriptProgram
}

func (s *programSpool) close() {
	if s.pcm != nil {
		removeProgramSpool(s.pcm)
	}
	for _, file := range s.deliveryFiles {
		file.Close()
	}
	for _, file := range s.deliveryScratch {
		removeProgramSpool(file)
	}
}

func removeProgramSpool(pcm *os.File) {
	pcm.Close()
	os.Remove(pcm.Name())
}

type programPurpose int

const (
	checkTimeline programPurpose = iota
	saveDelivery
	reproduceDelivery
)

func (p *Project) prepareProgram(explicit *ProgramPlan, purpose programPurpose, settings ProgramCacheOptions) (*programSpool, error) {
	view, err := p.inspectProgram(context.Background())
	if err != nil {
		return nil, err
	}
	defer view.Close()
	return view.spoolProgram(explicit, purpose, settings)
}

func (view *Inspection) spoolProgram(explicit *ProgramPlan, purpose programPurpose, settings ProgramCacheOptions) (*programSpool, error) {
	plan, err := view.activeProgramPlan(explicit)
	if err != nil {
		return nil, err
	}
	pcm, err := os.CreateTemp("", "cue-program-*.pcm")
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrMixArtifactStore, err)
	}
	spool := &programSpool{identity: view.Identity, pcm: pcm, manifest: ProgramManifest{
		InputRevision: view.Revision, Format: "wav", SampleRate: media.StereoRate, Channels: 2,
	}}
	cache := view.project.programCache(settings)
	defer cache.close()
	if err := spool.prepare(view, plan, purpose, cache); err != nil {
		spool.close()
		return nil, err
	}
	spool.cache = cache.stats
	return spool, nil
}

func (s *programSpool) prepare(view *Inspection, plan ProgramPlan, purpose programPurpose, cache *programCache) error {
	options := programAudioOptions{check: context.Background().Err, measureDry: true, cache: cache, rebuildLayers: purpose == reproduceDelivery}
	if purpose == saveDelivery {
		inputs, err := view.deliveryInputs(plan)
		if err != nil {
			return err
		}
		s.delivery = &inputs
		options.capture = func(chapter programScene, report ProgramChapter, audio media.Audio) error {
			lines, err := view.confirmedDeliveryLines(chapter, audio)
			if len(lines) != 0 {
				s.delivery.Lines[report.Scene] = lines
			}
			return err
		}
	}
	timeline, err := view.spoolProgramPCM(plan, s.pcm, options)
	if err != nil {
		return err
	}
	s.manifest.Chapters = timeline.chapters
	s.manifest.Transitions = append([]ProgramOverlap{}, timeline.transitions...)
	s.manifest.Placements, err = manifestPlacements(timeline.placements, func(int64) error { return nil })
	if err != nil {
		return err
	}
	s.manifest.Frames = timeline.frames
	s.manifest.DurationMS = media.DurationMS(timeline.frames, media.StereoRate)
	s.inputs = timeline.inputFingerprint(plan)
	return nil
}

func (s *programSpool) master(profile MasterProfile) error {
	if profile.LoudnessLUFS != nil {
		return s.masterLoudness(profile)
	}
	gain, ceiling := profile.levels()
	s.manifest.MasterMeasurements = &MasterMeasurements{MasterProfile: profile}
	if gain == 1 && ceiling == 1 && len(s.manifest.Transitions) == 0 && len(s.manifest.Placements) == 0 {
		for _, chapter := range s.manifest.Chapters {
			s.manifest.Peak = max(s.manifest.Peak, chapter.Peak)
		}
		s.manifest.PrePeak, s.manifest.PostPeak = s.manifest.Peak, s.manifest.Peak
		return nil
	}
	reader := io.NewSectionReader(s.pcm, 0, s.manifest.Frames*media.StereoFrameBytes)
	var writer io.Writer
	if gain != 1 {
		writer = io.NewOffsetWriter(s.pcm, 0)
	}
	pre, post, err := media.MasterStereoPCM(reader, writer, s.manifest.Frames, gain, ceiling, context.Background().Err)
	if errors.Is(err, media.ErrMasterOverload) || errors.Is(err, media.ErrMasterCeiling) {
		return masterSignalError(err)
	}
	if err != nil {
		return fmt.Errorf("%w: %w", ErrMixArtifactStore, err)
	}
	s.manifest.PrePeak, s.manifest.PostPeak, s.manifest.Peak = pre, post, post
	if gain != 1 {
		s.recordMasterRange()
	}
	return nil
}

func (s *programSpool) masterLoudness(profile MasterProfile) error {
	pcm, err := os.CreateTemp("", "cue-program-master-*.pcm")
	if err != nil {
		return fmt.Errorf("%w: %w", ErrMixArtifactStore, err)
	}
	defer func() {
		if s.pcm != pcm {
			removeProgramSpool(pcm)
		}
	}()
	newOutput := func() (io.Writer, error) { return io.NewOffsetWriter(pcm, 0), nil }
	measurements, err := masterLoudnessPCM(s.pcm, newOutput, s.manifest.Frames, profile, func(int64) error { return nil }, context.Background().Err)
	if errors.Is(err, ErrLoudnessUnreachable) {
		return err
	}
	if err != nil {
		return fmt.Errorf("%w: %w", ErrMixArtifactStore, err)
	}
	s.close()
	s.pcm = pcm
	s.manifest.MasterMeasurements = &measurements
	s.manifest.Peak = measurements.PostPeak
	s.recordMasterRange()
	return nil
}

func (s *programSpool) recordMasterRange() {
	s.cache.RecomputedRanges = slices.DeleteFunc(s.cache.RecomputedRanges, func(r ProgramCacheRange) bool {
		return r.Scene == ""
	})
	s.cache.RecomputedRanges = append(s.cache.RecomputedRanges, ProgramCacheRange{ReviewSpan: ReviewSpan{EndFrame: s.manifest.Frames}})
}

func (s *programSpool) pcmReader(at, frames int64) io.Reader {
	source := io.ReaderAt(s.pcm)
	if s.finished != nil {
		source = s.finished
	}
	var reader io.Reader = io.NewSectionReader(source, at*media.StereoFrameBytes, frames*media.StereoFrameBytes)
	if s.check != nil {
		reader = programCheckedReader{reader, s.check}
	}
	return reader
}

func (s *programSpool) writeMaster(w io.Writer) error {
	return media.WriteStereoWAV(w, s.manifest.Frames, s.pcmReader(0, s.manifest.Frames))
}

func (s *programSpool) writeMeasuredMaster(w io.Writer) error {
	meters := newProgramLoudnessMeter(s.manifest.Chapters, s.manifest.TruePeakDBTP)
	pcm := s.pcmReader(0, s.manifest.Frames)
	if err := media.WriteStereoWAV(w, s.manifest.Frames, io.TeeReader(pcm, meters)); err != nil {
		return err
	}
	s.manifest.Loudness = meters.finish()
	return nil
}

func (s *programSpool) writeChapter(w io.Writer, chapter ProgramChapter) error {
	frames := chapter.EndFrame - chapter.StartFrame
	return media.WriteStereoWAV(w, frames, s.pcmReader(chapter.StartFrame, frames))
}

func (p *Project) CheckProgram(plan *ProgramPlan, profile MasterProfile, cache ProgramCacheOptions) (Identity, ProgramManifest, ProgramCacheStats, error) {
	profile, err := profile.validated()
	if err != nil {
		return Identity{}, ProgramManifest{}, ProgramCacheStats{}, err
	}
	spool, err := p.prepareProgram(plan, checkTimeline, cache)
	if err != nil {
		return Identity{}, ProgramManifest{}, ProgramCacheStats{}, err
	}
	defer spool.close()
	if err := spool.master(profile); err != nil {
		return Identity{}, ProgramManifest{}, ProgramCacheStats{}, err
	}

	digest := sha256.New()
	if err := spool.writeMeasuredMaster(digest); err != nil {
		return Identity{}, ProgramManifest{}, ProgramCacheStats{}, fmt.Errorf("%w: %w", ErrMixArtifactStore, err)
	}
	spool.manifest.Digest = fmt.Sprintf("%x", digest.Sum(nil))
	return spool.identity, spool.manifest, spool.cache, nil
}

func (p *Project) RenderProgram(plan *ProgramPlan, profile MasterProfile, cache ProgramCacheOptions) (Identity, ProgramRender, ProgramCacheStats, error) {
	profile, err := profile.validated()
	if err != nil {
		return Identity{}, ProgramRender{}, ProgramCacheStats{}, err
	}
	spool, err := p.prepareProgram(plan, saveDelivery, cache)
	if err != nil {
		return Identity{}, ProgramRender{}, ProgramCacheStats{}, err
	}
	defer spool.close()
	if err := spool.master(profile); err != nil {
		return Identity{}, ProgramRender{}, ProgramCacheStats{}, err
	}
	return p.retainProgram(spool, plan)
}

func (p *Project) retainProgram(spool *programSpool, plan *ProgramPlan) (Identity, ProgramRender, ProgramCacheStats, error) {
	stageDir := "program-stage-" + rand.Text()
	if err := p.metadata.Mkdir(stageDir, 0o700); err != nil {
		return Identity{}, ProgramRender{}, ProgramCacheStats{}, fmt.Errorf("%w: %w", ErrMixArtifactStore, err)
	}
	defer p.metadata.RemoveAll(stageDir)
	staged := make(map[string]string)
	stage := func(write func(io.Writer) error, shareOriginal bool) (string, error) {
		temp := filepath.Join(stageDir, rand.Text())
		digest := sha256.New()
		if err := p.stageMedia(temp, func(f *os.File) error {
			if err := f.Chmod(0o600); err != nil {
				return err
			}
			return write(io.MultiWriter(f, digest))
		}); err != nil {
			return "", fmt.Errorf("%w: %w", ErrMixArtifactStore, err)
		}
		actual := fmt.Sprintf("%x", digest.Sum(nil))
		// Exact chapter copies can share immutable retained recording bytes.
		if shareOriginal && p.canShareRenderOriginal(actual) {
			return actual, p.metadata.Remove(temp)
		}
		staged[temp] = actual
		return actual, nil
	}
	// Use the original manifest fields for artifact identity. Loudness is
	// measured from the same PCM and can be added to an existing receipt.
	artifactManifest := spool.manifest
	artifactManifest.Chapters = slices.Clone(artifactManifest.Chapters)
	writeMaster := spool.writeMeasuredMaster
	if spool.measured {
		writeMaster = spool.writeMaster
		artifactManifest.Loudness = nil
		for i := range artifactManifest.Chapters {
			artifactManifest.Chapters[i].Loudness = nil
			artifactManifest.Chapters[i].Peak = 0
		}
	}
	digest := spool.manifest.Digest
	var err error
	if !spool.measured || p.verifyMedia(mixWAVName(digest), digest) != nil {
		digest, err = stage(writeMaster, false)
	}
	if err != nil {
		return Identity{}, ProgramRender{}, ProgramCacheStats{}, err
	}
	result := ProgramRender{Manifest: spool.manifest, ChapterArtifacts: make(map[string]MixArtifactRef)}
	result.Manifest.Digest = digest
	manifest, err := json.Marshal(result.Manifest)
	if err != nil {
		return Identity{}, ProgramRender{}, ProgramCacheStats{}, err
	}
	artifactManifest.Digest = digest
	artifactBytes, err := json.Marshal(artifactManifest)
	if err != nil {
		return Identity{}, ProgramRender{}, ProgramCacheStats{}, err
	}
	manifestDigest := sha256.Sum256(artifactBytes)
	artifact := func(scene, digest string) MixArtifactRef {
		// Bind refs to the saved inputs and the chapter role even if two
		// artifacts contain the same WAV. Media are shared by byte digest.
		hash := sha256.New()
		hash.Write([]byte("program/" + scene + "/"))
		hash.Write(manifestDigest[:])
		hash.Write([]byte(spool.inputs))
		return MixArtifactRef{Ref: fmt.Sprintf("%s%x", MixArtifactPrefix, hash.Sum(nil)), Digest: digest}
	}
	result.MixArtifactRef = artifact("", digest)
	refs := []MixArtifactRef{result.MixArtifactRef}
	chapterDigests := make(map[string]string)
	for _, chapter := range result.Manifest.Chapters {
		key := spool.deliveryChapterKeys[ReviewSpan{chapter.StartFrame, chapter.EndFrame}]
		digest := chapterDigests[key]
		if digest == "" {
			digest, err = stage(func(w io.Writer) error {
				return spool.writeChapter(w, chapter)
			}, spool.arrangement == nil)
			if err != nil {
				return Identity{}, ProgramRender{}, ProgramCacheStats{}, err
			}
			if key != "" {
				chapterDigests[key] = digest
			}
		}
		id := strings.TrimPrefix(chapter.Scene, ScenePrefix)
		ref := artifact(id, digest)
		refs = append(refs, ref)
		result.ChapterArtifacts[id] = ref
	}
	record := func(tx *catalogTx) error {
		current, err := tx.identity(p.initial)
		if err != nil {
			return err
		}
		result.Stale = new(current.Revision != spool.identity.Revision)
		receipt, err := json.Marshal(savedProgramRender{ProgramRender: result, ExplicitPlan: plan, Inputs: spool.inputs, Delivery: spool.delivery, Arrangement: spool.arrangement})
		if err != nil {
			return err
		}
		if err := tx.recordMixArtifacts(refs, "program", manifest); err != nil {
			return err
		}
		if _, err := tx.Exec(programRenderSchema); err != nil {
			return err
		}
		if _, err := tx.Exec(`INSERT INTO program_renders (ref, receipt) VALUES (?, ?)
			ON CONFLICT (ref) DO UPDATE SET receipt = excluded.receipt`, result.Ref, string(receipt)); err != nil {
			return err
		}
		_, err = tx.Exec(`INSERT INTO latest_program_render (id, receipt) VALUES (1, ?)
			ON CONFLICT (id) DO UPDATE SET receipt = excluded.receipt`, string(receipt))
		if err != nil {
			return err
		}
		return tx.recordOutput(result.Ref)
	}
	if spool.arrangement == nil {
		result.Restored, err = p.publishMixArtifacts(staged, "", record)
	} else {
		result.Restored, err = p.publishProgramArtifacts(staged, record)
	}
	if err != nil {
		return Identity{}, ProgramRender{}, ProgramCacheStats{}, err
	}
	return spool.identity, result, spool.cache, nil
}

func (p *Project) publishProgramArtifacts(staged map[string]string, record func(*catalogTx) error) ([]string, error) {
	// Verify reusable WAVs before taking the writer lock. Only publication
	// and recovery of a name need to be serialized with other writers.
	for stage, digest := range staged {
		if p.verifyMedia(mixWAVName(digest), digest) == nil {
			delete(staged, stage)
		}
	}
	tx, err := p.beginCatalog(catalogWrite)
	if err != nil {
		return nil, err
	}
	defer tx.close()
	restored, err := p.publishRenderMedia(tx, staged, false, "", nil)
	if err != nil {
		return nil, err
	}
	if err := record(tx); err != nil {
		return nil, err
	}
	return restored, tx.Commit()
}

func (p *Project) ShowProgram() (Identity, ProgramRender, error) {
	view, err := p.Inspect(context.Background())
	if err != nil {
		return Identity{}, ProgramRender{}, err
	}
	defer view.Close()

	saved, err := view.tx.latestProgramRender()
	if err != nil {
		return Identity{}, ProgramRender{}, err
	}
	if saved.Ref == "" {
		return Identity{}, ProgramRender{}, sceneProblem(ErrProgramMissing, "program", "render the current active scenes as a program")
	}
	saved.Stale = new(view.programRenderStale(saved))
	return view.Identity, saved.ProgramRender, nil
}

func (tx *catalogTx) latestProgramRender() (savedProgramRender, error) {
	var saved savedProgramRender
	exists, err := tx.hasDeliveryTable("latest_program_render")
	if err != nil || !exists {
		return saved, err
	}
	var receipt string
	err = tx.QueryRow(`SELECT receipt FROM latest_program_render WHERE id = 1`).Scan(&receipt)
	if errors.Is(err, sql.ErrNoRows) {
		return saved, nil
	}
	if err == nil {
		err = json.Unmarshal([]byte(receipt), &saved)
	}
	return saved, err
}

func (v *Inspection) programRenderStale(saved savedProgramRender) bool {
	if saved.Arrangement != nil {
		if saved.Stale != nil && *saved.Stale {
			return true
		}
		current, err := programRun(v).Program(true)
		if err != nil || current.deliveryFingerprint() != saved.Inputs {
			return true
		}
		issues, _ := v.project.deliveryInputProblems(current)
		return len(issues) != 0
	}
	plan, err := v.activeProgramPlan(saved.ExplicitPlan)
	if err != nil {
		return true
	}
	timeline, err := v.inspectProgramTimeline(plan, programAudioOptions{check: v.tx.ctx.Err, measureDry: true}, nil)
	if err != nil {
		return true
	}
	for _, placement := range timeline.placements {
		if err := v.project.verifyMedia((Sound{Digest: placement.DryDigest}).wavName(), placement.DryDigest); err != nil {
			return true
		}
	}
	if saved.Inputs == "" {
		// Older receipts do not store the source plan. Check the surviving
		// chapter identities, allowing those renders to retain explicit gaps.
		edit, err := v.savedProgramEdit()
		if err != nil {
			return true
		}
		old := saved.Manifest.Chapters
		if len(old) != len(timeline.chapters) {
			return true
		}
		for i, chapter := range timeline.chapters {
			prior := old[i]
			if prior.Scene != chapter.Scene || prior.SceneRevision != chapter.SceneRevision ||
				prior.DryDigest != chapter.DryDigest || prior.RenderedDigest != chapter.RenderedDigest {
				return true
			}
			if edit.Order != nil && (prior.StartFrame != chapter.StartFrame || prior.EndFrame != chapter.EndFrame) {
				return true
			}
		}
		return len(plan.Transitions) != 0 || len(plan.Placements) != 0
	}
	return saved.Inputs != timeline.inputFingerprint(plan)
}
