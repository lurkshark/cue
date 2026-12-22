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
	"strings"

	"github.com/lurkshark/cue/packages/cue/internal/media"
)

const programRenderSchema = `CREATE TABLE IF NOT EXISTS latest_program_render (
	id INTEGER PRIMARY KEY CHECK (id = 1),
	receipt TEXT NOT NULL
) STRICT`

type ProgramRender struct {
	MixArtifactRef
	Manifest         ProgramManifest           `json:"manifest"`
	ChapterArtifacts map[string]MixArtifactRef `json:"chapter_artifacts"`
}

// The spool contains chapter PCM in playback order with gaps omitted. It
// bounds retained memory to one scene and lets both export paths copy the same
// samples. The gaps are generated in fixed-size buffers when writing the master.
type programSpool struct {
	identity Identity
	manifest ProgramManifest
	pcm      *os.File
}

func (s *programSpool) close() {
	s.pcm.Close()
	os.Remove(s.pcm.Name())
}

func (p *Project) prepareProgram(plan ProgramPlan) (*programSpool, error) {
	view, err := p.Inspect(context.Background())
	if err != nil {
		return nil, err
	}
	defer view.Close()
	pcm, err := os.CreateTemp("", "cue-program-*.pcm")
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrMixArtifactStore, err)
	}
	spool := &programSpool{identity: view.Identity, pcm: pcm, manifest: ProgramManifest{
		InputRevision: view.Revision, Format: "wav", SampleRate: media.StereoRate, Channels: 2,
	}}
	options := programAudioOptions{check: context.Background().Err, measureDry: true}
	frames, err := view.walkProgram(plan, options, func(_ programScene, chapter ProgramChapter, audio media.Audio) error {
		facts, err := audio.Probe(options.check)
		if err != nil {
			return err
		}
		if err := audio.WritePCM(pcm); err != nil {
			return fmt.Errorf("%w: %w", ErrMixArtifactStore, err)
		}
		chapter.RenderedDigest, chapter.Peak = facts.Digest, facts.Peak
		spool.manifest.Chapters = append(spool.manifest.Chapters, chapter)
		spool.manifest.Peak = max(spool.manifest.Peak, chapter.Peak)
		return nil
	})
	if err != nil {
		spool.close()
		return nil, err
	}
	spool.manifest.Frames = frames
	spool.manifest.DurationMS = media.DurationMS(frames, media.StereoRate)
	return spool, nil
}

func (s *programSpool) writeMaster(w io.Writer) error {
	var parts []io.Reader
	var offset, position int64
	for _, chapter := range s.manifest.Chapters {
		if gap := chapter.StartFrame - position; gap > 0 {
			parts = append(parts, io.LimitReader(programSilence{}, gap*media.StereoFrameBytes))
		}
		size := (chapter.EndFrame - chapter.StartFrame) * media.StereoFrameBytes
		parts = append(parts, io.NewSectionReader(s.pcm, offset, size))
		offset += size
		position = chapter.EndFrame
	}
	return media.WriteStereoWAV(w, s.manifest.Frames, io.MultiReader(parts...))
}

type programSilence struct{}

func (programSilence) Read(p []byte) (int, error) {
	clear(p)
	return len(p), nil
}

func (p *Project) CheckProgram(plan ProgramPlan) (Identity, ProgramManifest, error) {
	spool, err := p.prepareProgram(plan)
	if err != nil {
		return Identity{}, ProgramManifest{}, err
	}
	defer spool.close()

	digest := sha256.New()
	if err := spool.writeMaster(digest); err != nil {
		return Identity{}, ProgramManifest{}, fmt.Errorf("%w: %w", ErrMixArtifactStore, err)
	}
	spool.manifest.Digest = fmt.Sprintf("%x", digest.Sum(nil))
	return spool.identity, spool.manifest, nil
}

func (p *Project) RenderProgram(plan ProgramPlan) (Identity, ProgramRender, error) {
	spool, err := p.prepareProgram(plan)
	if err != nil {
		return Identity{}, ProgramRender{}, err
	}
	defer spool.close()
	result := ProgramRender{Manifest: spool.manifest, ChapterArtifacts: make(map[string]MixArtifactRef)}
	staged := make(map[string]string)
	defer func() {
		for name := range staged {
			p.metadata.Remove(name)
		}
	}()
	stage := func(write func(io.Writer) error) (string, error) {
		temp := "program-stage-" + rand.Text()
		digest := sha256.New()
		if err := p.stageMedia(temp, func(f *os.File) error {
			return write(io.MultiWriter(f, digest))
		}); err != nil {
			return "", fmt.Errorf("%w: %w", ErrMixArtifactStore, err)
		}
		actual := fmt.Sprintf("%x", digest.Sum(nil))
		staged[temp] = actual
		return actual, nil
	}
	digest, err := stage(spool.writeMaster)
	if err != nil {
		return Identity{}, ProgramRender{}, err
	}
	result.Manifest.Digest = digest
	manifest, err := json.Marshal(result.Manifest)
	if err != nil {
		return Identity{}, ProgramRender{}, err
	}
	manifestDigest := sha256.Sum256(manifest)
	artifact := func(scene, digest string) MixArtifactRef {
		// Bind refs to the saved inputs and the chapter role even if two
		// artifacts contain the same WAV. Media are shared by byte digest.
		hash := sha256.New()
		hash.Write([]byte("program/" + scene + "/"))
		hash.Write(manifestDigest[:])
		return MixArtifactRef{Ref: fmt.Sprintf("%s%x", MixArtifactPrefix, hash.Sum(nil)), Digest: digest}
	}
	result.MixArtifactRef = artifact("", digest)
	refs := []MixArtifactRef{result.MixArtifactRef}
	var offset int64
	for _, chapter := range result.Manifest.Chapters {
		frames := chapter.EndFrame - chapter.StartFrame
		size := frames * media.StereoFrameBytes
		digest, err := stage(func(w io.Writer) error {
			return media.WriteStereoWAV(w, frames, io.NewSectionReader(spool.pcm, offset, size))
		})
		if err != nil {
			return Identity{}, ProgramRender{}, err
		}
		if digest != chapter.RenderedDigest {
			return Identity{}, ProgramRender{}, fmt.Errorf("%w: chapter %s no longer matches its digest", ErrMixArtifactStore, chapter.Scene)
		}
		offset += size
		id := strings.TrimPrefix(chapter.Scene, ScenePrefix)
		ref := artifact(id, digest)
		refs = append(refs, ref)
		result.ChapterArtifacts[id] = ref
	}
	receipt, err := json.Marshal(result)
	if err != nil {
		return Identity{}, ProgramRender{}, err
	}
	err = p.publishMixArtifacts(staged, "", func(tx *catalogTx) error {
		if err := tx.recordMixArtifacts(refs, "program", manifest); err != nil {
			return err
		}
		if _, err := tx.Exec(programRenderSchema); err != nil {
			return err
		}
		_, err := tx.Exec(`INSERT INTO latest_program_render (id, receipt) VALUES (1, ?)
			ON CONFLICT (id) DO UPDATE SET receipt = excluded.receipt`, string(receipt))
		return err
	})
	if err != nil {
		return Identity{}, ProgramRender{}, err
	}
	return spool.identity, result, nil
}

func (p *Project) ShowProgram() (Identity, ProgramRender, error) {
	view, err := p.Inspect(context.Background())
	if err != nil {
		return Identity{}, ProgramRender{}, err
	}
	defer view.Close()

	missing := sceneProblem(ErrProgramMissing, "program", "run cue program to assemble the current active scenes")
	if view.tx == nil {
		return Identity{}, ProgramRender{}, missing
	}
	var exists bool
	if err := view.tx.QueryRow(`SELECT EXISTS(SELECT 1 FROM sqlite_schema WHERE type = 'table' AND name = 'latest_program_render')`).Scan(&exists); err != nil {
		return Identity{}, ProgramRender{}, err
	}
	if !exists {
		return Identity{}, ProgramRender{}, missing
	}
	var receipt string
	err = view.tx.QueryRow(`SELECT receipt FROM latest_program_render WHERE id = 1`).Scan(&receipt)
	if errors.Is(err, sql.ErrNoRows) {
		return Identity{}, ProgramRender{}, missing
	}
	if err != nil {
		return Identity{}, ProgramRender{}, err
	}
	var result ProgramRender
	err = json.Unmarshal([]byte(receipt), &result)
	return view.Identity, result, err
}
