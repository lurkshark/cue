package entry

import (
	"crypto/rand"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/lurkshark/cue/packages/cue/internal/hosted"
	"github.com/lurkshark/cue/packages/cue/internal/media"
	"github.com/lurkshark/cue/packages/cue/internal/project"
)

type auditionReceipt struct {
	Handle     string `json:"handle"`
	Label      string `json:"label"`
	Digest     string `json:"digest"`
	Stage      string `json:"stage"`
	DurationMS int64  `json:"duration_ms"`
	ExpiresAt  int64  `json:"expires_at"`
	media.AudioTimeMap
}

func auditionReceipts(auditions []hosted.Audition, now time.Time) []auditionReceipt {
	receipts := make([]auditionReceipt, 0, len(auditions))
	expiresAt := now.Add(audioHandleLifetime).UnixMilli()
	for _, audition := range auditions {
		m := audition.Audio.Metadata()
		receipts = append(receipts, auditionReceipt{
			Handle: audioHandlePrefix + rand.Text(), ExpiresAt: expiresAt, Label: audition.Label,
			Digest: m.Digest, Stage: m.Stage, AudioTimeMap: m.TimeMap,
			DurationMS: media.DurationMS(m.Frames, media.StereoRate),
		})
	}
	return receipts
}

func retainedRunAuditions(receipts []auditionReceipt, auditions []hosted.Audition) []project.RunAudition {
	result := make([]project.RunAudition, len(receipts))
	for i, reply := range receipts {
		result[i] = project.RunAudition{
			RetainedAudition: project.RetainedAudition{
				Handle: reply.Handle, Label: reply.Label, SourceDigest: reply.Digest, Stage: reply.Stage,
				StartFrame: reply.StartFrame, EndFrame: reply.EndFrame, ExpiresAt: reply.ExpiresAt,
			},
			Audio: auditions[i].Audio,
		}
	}
	return result
}

func (h audioHandles) saveAuditions(p *project.Project, identity project.Identity, receipts []auditionReceipt, auditions []hosted.Audition, deadline time.Time) (func(), *commandError) {
	var saved []string
	cleanup := func() {
		for _, handle := range saved {
			h.removeAudition(handle)
		}
	}
	if len(auditions) == 0 {
		return cleanup, nil
	}
	for i, audition := range auditions {
		if err := hosted.CheckDeadline(deadline); err != nil {
			cleanup()
			return nil, scriptError(err)
		}
		reply := receipts[i]
		result := listenResult{
			Identity: &identity, Label: reply.Label, Digest: reply.Digest, Stage: reply.Stage,
			DurationMS: reply.DurationMS, SourceSampleRate: media.StereoRate,
			SampleRate: media.StereoRate, Channels: 2, Guidance: listenGuidance,
			StartFrame: reply.StartFrame, EndFrame: reply.EndFrame,
		}
		receipt := playbackReceipt{listenResult: result, Source: []byte(p.RootPath()), ExpiresAt: reply.ExpiresAt}
		if diagnostic := h.writePreviewWAV(reply.Handle, receipt, audition.Audio.WriteWAV); diagnostic != nil {
			cleanup()
			return nil, diagnostic
		}
		saved = append(saved, reply.Handle)
	}
	if err := hosted.CheckDeadline(deadline); err != nil {
		cleanup()
		return nil, scriptError(err)
	}
	return cleanup, nil
}

func (h audioHandles) savePreviewWAV(handle string, receipt playbackReceipt, wav []byte) *commandError {
	return h.writePreviewWAV(handle, receipt, func(w io.Writer) error {
		_, err := w.Write(wav)
		return err
	})
}

func (h audioHandles) writePreviewWAV(handle string, receipt playbackReceipt, write func(io.Writer) error) *commandError {
	cache := h.cacheDir()
	if cache == "" || os.MkdirAll(cache, 0o700) != nil {
		return auditionStoreError()
	}
	path := h.auditionPath(handle)
	file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return auditionStoreError()
	}
	digest := sha256.New()
	if err := errors.Join(write(io.MultiWriter(file, digest)), file.Close()); err != nil {
		os.Remove(path)
		return auditionStoreError()
	}
	receipt.PreviewDigest = fmt.Sprintf("%x", digest.Sum(nil))
	if receipt.Digest == "" {
		receipt.Digest = receipt.PreviewDigest
	}
	if diagnostic := h.store(handle, receipt); diagnostic != nil {
		os.Remove(path)
		return auditionStoreError()
	}
	return nil
}

func (h audioHandles) removeAudition(handle string) {
	os.Remove(filepath.Join(h.cacheDir(), strings.TrimPrefix(handle, audioHandlePrefix)+".json"))
	os.Remove(h.auditionPath(handle))
}

func (h audioHandles) auditionPath(handle string) string {
	return filepath.Join(h.cacheDir(), strings.TrimPrefix(handle, audioHandlePrefix)+".wav")
}

func (r playbackReceipt) checkAuditionScope(handle, override string) *commandError {
	p, err := project.Resolve(override)
	if err == nil {
		defer p.Close()
		if p.RootPath() == string(r.Source) && p.ID() == r.Project {
			if err := p.PrepareCatalog(); err != nil {
				return projectError(err)
			}
			return nil
		}
	}
	return &commandError{Code: "INVALID_AUDIO_HANDLE", Subject: handle,
		Message: "This audition belongs to a different project.", Hint: "Reopen the project that issued the handle or repeat the audition command."}
}

func retainedAuditionReceipt(ref, override string) (playbackReceipt, *commandError) {
	p, err := project.Resolve(override)
	if err != nil {
		return playbackReceipt{}, nil
	}
	defer p.Close()
	if err := p.PrepareCatalog(); err != nil {
		return playbackReceipt{}, projectError(err)
	}
	id, audition, err := p.RetainedAudition(ref)
	if errors.Is(err, project.ErrAuditionMissing) {
		return playbackReceipt{}, nil
	}
	if err != nil || audition.StartFrame < 0 || audition.EndFrame <= audition.StartFrame ||
		audition.EndFrame-audition.StartFrame > hosted.MaxAuditionFrames || len(audition.WAVDigest) != 64 {
		return playbackReceipt{}, staleAudition(ref)
	}
	return playbackReceipt{
		listenResult: listenResult{
			Identity: &id, Label: audition.Label, Digest: audition.SourceDigest, Stage: audition.Stage,
			StartFrame: audition.StartFrame, EndFrame: audition.EndFrame,
			DurationMS:       media.DurationMS(audition.EndFrame-audition.StartFrame, media.StereoRate),
			SourceSampleRate: media.StereoRate, SampleRate: media.StereoRate, Channels: 2, Guidance: listenGuidance,
		},
		Source: []byte(p.RootPath()), PreviewDigest: audition.WAVDigest, ExpiresAt: audition.ExpiresAt, retained: true,
	}, nil
}

func (h audioHandles) openAudition(r playbackReceipt, handle string) (*os.File, error) {
	if !r.retained {
		return media.OpenAudio(h.auditionPath(handle))
	}
	p, err := project.Resolve(string(r.Source))
	if err != nil {
		return nil, err
	}
	defer p.Close()
	if p.ID() != r.Project {
		return nil, project.ErrAuditionMissing
	}
	return p.OpenRetainedAudition(r.PreviewDigest)
}

func (h audioHandles) auditionWindow(r playbackReceipt, handle string) (media.Window, *commandError) {
	file, err := h.openAudition(r, handle)
	if err != nil {
		return media.Window{}, staleAudition(handle)
	}
	defer file.Close()
	frames := r.EndFrame - r.StartFrame
	window, err := media.ReadWindowFrom(io.LimitReader(file, media.StereoWAVSize(frames)+1), r.Label, func(int64) (int64, int64) {
		return 0, frames
	})
	if err != nil || window.Digest != r.PreviewDigest || window.SampleRate != media.StereoRate ||
		window.Channels != 2 || window.Frames != frames {
		return media.Window{}, staleAudition(handle)
	}
	return window, nil
}

func staleAudition(handle string) *commandError {
	return &commandError{Code: "STALE_AUDIO_SOURCE", Subject: handle, Message: "The saved audition audio is unavailable or damaged.",
		Hint: "Repeat the audition command to regenerate the audio."}
}

func auditionStoreError() *commandError {
	return &commandError{Code: "AUDIO_HANDLE_STORE_FAILED", Message: "Cue could not save the audition.",
		Hint: "Set XDG_CACHE_HOME to an absolute writable directory and retry the audition."}
}
