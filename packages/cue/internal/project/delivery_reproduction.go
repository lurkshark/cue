package project

import (
	"crypto/sha256"
	"fmt"
	"strings"

	"github.com/lurkshark/cue/packages/cue/internal/media"
)

type coldProgram struct {
	Status   string         `json:"status"`
	Digest   string         `json:"digest,omitempty"`
	Frames   int64          `json:"frames,omitempty"`
	Chapters []auditChapter `json:"chapters,omitempty"`
}

// Hash the same WAV streams as a real export, without staging artifacts or
// updating the selected render. An explicit plan is part of the saved receipt.
func (v *Inspection) reproduce(saved savedProgramRender, profile MasterProfile) (*coldProgram, error) {
	if profile.LoudnessLUFS != nil {
		// Recalculate the gain and reduction from the saved target and ceiling.
		profile = MasterProfile{LoudnessLUFS: profile.LoudnessLUFS, TruePeakDBTP: profile.TruePeakDBTP}
	}
	profile, err := profile.validated()
	if err != nil {
		return nil, err
	}
	spool, err := v.spoolProgram(saved.ExplicitPlan, reproduceDelivery, ProgramCacheOptions{Bypass: true})
	if err != nil {
		return nil, err
	}
	defer spool.close()
	if err := spool.master(profile); err != nil {
		return nil, err
	}
	hash := sha256.New()
	if err := spool.writeMaster(hash); err != nil {
		return nil, err
	}
	result := &coldProgram{Status: "mismatch", Digest: fmt.Sprintf("%x", hash.Sum(nil)), Frames: spool.manifest.Frames}
	match := result.Digest == saved.Digest && result.Frames == saved.Manifest.Frames && len(spool.manifest.Chapters) == len(saved.Manifest.Chapters)
	for i, chapter := range spool.manifest.Chapters {
		hash.Reset()
		if err := spool.writeChapter(hash, chapter); err != nil {
			return nil, err
		}
		digest := fmt.Sprintf("%x", hash.Sum(nil))
		chapter.Placements = nil
		result.Chapters = append(result.Chapters, auditChapter{ProgramChapter: chapter, ArtifactDigest: digest})
		if match {
			prior := saved.Manifest.Chapters[i]
			id := strings.TrimPrefix(chapter.Scene, ScenePrefix)
			match = chapter.Scene == prior.Scene && chapter.StartFrame == prior.StartFrame && chapter.EndFrame == prior.EndFrame &&
				chapter.DryDigest == prior.DryDigest && chapter.RenderedDigest == prior.RenderedDigest &&
				digest == saved.ChapterArtifacts[id].Digest
		}
	}
	if match {
		result.Status = "reproduced"
	}
	return result, nil
}

// Recompile the selected layers from the committed directions and recordings.
// The saved mix is review evidence and must not supply the samples here.
func (v *Inspection) rebuildLayeredMix(chapter programScene, take Take, settings *layeredMixSettings) (media.Audio, error) {
	view, err := v.approvals()
	if err != nil {
		return media.Audio{}, err
	}
	scene := chapter.scene.Scene
	selected := view.selections[chapter.id]
	draft, err := parseLayeredDraft(settings.Draft, scene.Ref)
	if err != nil {
		return media.Audio{}, err
	}
	mix, err := compileLayeredMix(v.tx, scene, take, selected, draft, scene.Ref, v.project.defaultLayeredRender(v.tx, true))
	return mix.audio, err
}
