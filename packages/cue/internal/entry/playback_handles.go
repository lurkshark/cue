package entry

import (
	"bytes"
	"crypto/rand"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/lurkshark/cue/packages/cue/internal/hosted"
	"github.com/lurkshark/cue/packages/cue/internal/media"
	"github.com/lurkshark/cue/packages/cue/internal/project"
)

const (
	audioHandlePrefix   = "audio:"
	audioHandleLifetime = time.Hour
)

var cacheTokenID = regexp.MustCompile(`^[A-Z2-7]{26,64}$`)

type audioHandles struct {
	getenv func(string) string
	now    func() time.Time
	attach func([]byte)
}

type playbackReceipt struct {
	listenResult
	Source         []byte                `json:"source"` // Keep filesystem path bytes even on systems allowing non-UTF-8 names.
	ExpiresAt      int64                 `json:"expires_at"`
	TakeRef        string                `json:"take_ref,omitempty"` // Retained playback reference. Source is its project root.
	PreparedReview bool                  `json:"prepared_review,omitempty"`
	PreviewDigest  string                `json:"preview_digest,omitempty"` // Digest of the audition WAV.
	Conversion     *media.ListenInterval `json:"conversion,omitempty"`
	retained       bool
}

func (r playbackReceipt) isReviewPage() bool {
	return r.PreparedReview || r.Stage == project.RawReviewStage && r.PreviewDigest == ""
}

func (h audioHandles) issue(req listenRequest, result listenResult) (any, *commandError) {
	id := rand.Text()
	reply := struct {
		listenResult
		Handle    string `json:"handle"`
		ExpiresAt int64  `json:"expires_at"`
	}{listenResult: result, Handle: audioHandlePrefix + id, ExpiresAt: h.now().Add(audioHandleLifetime).UnixMilli()}
	reply.AudioURL = ""
	reply.NextArgs = []string{"listen", reply.Handle, "--out", "<path>"}
	reply.Guidance += " Omit --out <path> to play or choose a fresh WAV path."
	if !fitsListenBudget(req.budget, reply, 0) {
		return nil, listenSizeError()
	}

	path := req.file
	var takeRef string
	if req.projectRoot != "" {
		path, takeRef = req.projectRoot, req.file
		if len(result.NextArgs) != 0 {
			next := result.NextArgs
			if req.projectOverride != "" {
				next = next[2:]
			}
			result.NextArgs = scopedArgs(path, next...)
		}
	} else if !filepath.IsAbs(path) {
		cwd, err := os.Getwd()
		if err != nil {
			return nil, handleStoreError()
		}
		cwd, err = filepath.EvalSymlinks(cwd)
		if err != nil {
			return nil, handleStoreError()
		}
		// Keep path components intact so a symlink followed by ".." resolves as it did at issue time.
		path = cwd + string(filepath.Separator) + path
	}
	if takeRef == "" && len(result.NextArgs) != 0 {
		result.NextArgs[1] = path
	}
	result.AudioURL = ""
	result.EditorialPolicy = nil // The authority in the immediate reply belongs to that request's snapshot.
	receipt := playbackReceipt{listenResult: result, Source: []byte(path), ExpiresAt: reply.ExpiresAt, TakeRef: takeRef, Conversion: result.conversion}
	if diagnostic := h.store(reply.Handle, receipt); diagnostic != nil {
		return nil, diagnostic
	}
	return reply, nil
}

func (h audioHandles) store(handle string, receipt playbackReceipt) *commandError {
	cache := h.cacheDir()
	if cache == "" || os.MkdirAll(cache, 0o700) != nil {
		return handleStoreError()
	}
	name := filepath.Join(cache, strings.TrimPrefix(handle, audioHandlePrefix)+".json")
	file, err := os.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return handleStoreError()
	}
	if err := errors.Join(json.NewEncoder(file).Encode(receipt), file.Close()); err != nil {
		os.Remove(name)
		return handleStoreError()
	}
	return nil
}

func (h audioHandles) cacheDir() string {
	return cueCacheDir(h.getenv, "playback-handles-v1")
}

func cueCacheDir(getenv func(string) string, kind string) string {
	base := getenv("XDG_CACHE_HOME")
	if !filepath.IsAbs(base) {
		home := getenv("HOME")
		switch runtime.GOOS {
		case "windows":
			base = getenv("LOCALAPPDATA")
		case "darwin":
			if filepath.IsAbs(home) {
				base = filepath.Join(home, "Library", "Caches")
			}
		default:
			if filepath.IsAbs(home) {
				base = filepath.Join(home, ".cache")
			}
		}
	}
	if !filepath.IsAbs(base) {
		return ""
	}
	return filepath.Join(base, "cue", kind)
}

func (h audioHandles) lookup(ref, override string) (playbackReceipt, *commandError) {
	invalid := &commandError{Code: "INVALID_AUDIO_HANDLE", Message: "The audio handle is invalid or unknown.", Hint: "Use the complete handle from cue listen or cue review, or reopen the original audio for a fresh handle.", Subject: ref}
	id := strings.TrimPrefix(ref, audioHandlePrefix)
	if !cacheTokenID.MatchString(id) {
		return playbackReceipt{}, invalid
	}
	var data []byte
	if cache := h.cacheDir(); cache != "" {
		data, _ = os.ReadFile(filepath.Join(cache, id+".json"))
	}
	if len(data) == 0 {
		receipt, diagnostic := retainedAuditionReceipt(ref, override)
		switch {
		case diagnostic != nil:
			return playbackReceipt{}, diagnostic
		case receipt.retained:
			return h.unexpired(ref, receipt)
		default:
			return playbackReceipt{}, invalid
		}
	}
	var receipt playbackReceipt

	if json.Unmarshal(data, &receipt) != nil ||
		!filepath.IsAbs(string(receipt.Source)) || len(receipt.Digest) != 64 ||
		(receipt.TakeRef != "" && (receipt.Identity == nil || !project.IsRetainedPlaybackRef(receipt.TakeRef))) ||
		receipt.SourceSampleRate <= 0 || receipt.StartFrame < 0 || receipt.EndFrame <= receipt.StartFrame ||
		(receipt.SampleRate != media.StereoRate || receipt.Channels != 2) &&
			(receipt.SampleRate != media.CompactRate || receipt.Channels != 1) {
		return playbackReceipt{}, invalid
	}
	if receipt.PreviewDigest != "" {
		if len(receipt.PreviewDigest) != 64 || receipt.Identity == nil || receipt.TakeRef != "" ||
			receipt.Stage == "" || receipt.Channels != 2 || receipt.SourceSampleRate != media.StereoRate ||
			receipt.EndFrame-receipt.StartFrame > hosted.MaxAuditionFrames {
			return playbackReceipt{}, invalid
		}
		if diagnostic := receipt.checkAuditionScope(ref, override); diagnostic != nil {
			return playbackReceipt{}, diagnostic
		}
	} else if receipt.isReviewPage() && (receipt.TakeRef == "" || receipt.Channels != 1 || receipt.Stage == project.SoundStage) ||
		receipt.Stage != "" && receipt.Stage != project.RawReviewStage && receipt.Stage != project.EditReviewStage && receipt.Stage != project.SoundStage && receipt.Stage != project.MixReviewStage && receipt.Stage != project.ProgramReviewStage && receipt.Stage != project.DeliveryReviewStage {
		return playbackReceipt{}, invalid
	}
	if span := receipt.Conversion; span != nil && (receipt.PreviewDigest != "" || receipt.isReviewPage() ||
		span.Start < 0 || span.Start > receipt.StartFrame || span.End < receipt.EndFrame) {
		return playbackReceipt{}, invalid
	}
	return h.unexpired(ref, receipt)
}

func (h audioHandles) unexpired(ref string, receipt playbackReceipt) (playbackReceipt, *commandError) {
	if h.now().UnixMilli() >= receipt.ExpiresAt {
		hint := "Run cue listen on the source file to obtain a new handle."
		if receipt.TakeRef != "" {
			hint = "Run cue listen on the retained reference in its project to obtain a new handle."
		}
		if receipt.isReviewPage() {
			hint = "Reopen the page with cue review to obtain a new handle."
		}
		if receipt.PreviewDigest != "" {
			hint = "Repeat the audition command to regenerate the audio."
		}
		return playbackReceipt{}, &commandError{Code: "AUDIO_HANDLE_EXPIRED", Message: "The audio handle has expired.", Hint: hint, Subject: ref}
	}
	return receipt, nil
}

func (h audioHandles) show(ref, override string) (any, *commandError) {
	receipt, diagnostic := h.lookup(ref, override)
	if diagnostic != nil {
		return nil, diagnostic
	}
	if receipt.PreviewDigest != "" {
		if _, diagnostic := h.auditionWindow(receipt, ref); diagnostic != nil {
			return nil, diagnostic
		}
	} else {
		file, _, diagnostic := receipt.openSource(ref)
		if diagnostic != nil {
			return nil, diagnostic
		}
		defer file.Close()
		digest, err := media.Digest(file)
		if err != nil || digest != receipt.Digest {
			return nil, receipt.staleSource(ref)
		}
	}
	stage := receipt.Stage
	if stage == "" {
		stage = "source"
	}
	return struct {
		*project.Identity
		Handle       string `json:"handle"`
		Digest       string `json:"digest"`
		Stage        string `json:"stage"`
		TimeOriginMS int64  `json:"time_origin_ms"`
		DurationMS   int64  `json:"duration_ms"`
		ExpiresAt    int64  `json:"expires_at"`
	}{receipt.Identity, ref, receipt.Digest, stage, media.FloorMS(receipt.StartFrame, receipt.SourceSampleRate), receipt.DurationMS, receipt.ExpiresAt}, nil
}

func (h audioHandles) export(req listenRequest) (any, *commandError) {
	receipt, diagnostic := h.lookup(req.file, req.projectOverride)
	if diagnostic != nil {
		return nil, diagnostic
	}
	result := receipt.listenResult
	if req.endMS > receipt.DurationMS {
		return nil, handleRangeError(req.file)
	}
	window, mix, diagnostic := h.playbackWindow(receipt, req.file)
	if diagnostic != nil {
		return nil, diagnostic
	}
	sourceFrames := receipt.EndFrame - receipt.StartFrame
	frames := sourceFrames
	if receipt.isReviewPage() {
		frames = window.Frames
		result.MixMethod = mix
		mix = "mono" // The cached audio is already downmixed.
	}
	var fullStart, fullEnd int64
	if span := receipt.Conversion; span != nil {
		frames = span.End - span.Start
		fullStart = span.OutputFrame(receipt.StartFrame, receipt.SourceSampleRate, result.SampleRate)
		fullEnd = span.OutputFrame(receipt.EndFrame, receipt.SourceSampleRate, result.SampleRate)
	} else {
		fullEnd = int64(window.OutputFrames(frames, result.SampleRate))
	}
	var next []string
	if req.output == "" {
		limit := int64(20000)
		if result.Channels == 2 {
			limit = 3500
		}
		until := req.endMS
		if until == 0 {
			until = receipt.DurationMS
		}
		if until-req.startMS > limit {
			req.endMS = req.startMS + limit
			next = scopedArgs(req.projectOverride, "listen", req.file, strconv.FormatInt(req.endMS, 10), strconv.FormatInt(until, 10))
		}
	}
	start, end := fullStart, fullEnd
	if req.endMS != 0 {
		rate := int64(result.SampleRate)
		start = fullStart + media.FrameAtMS(req.startMS, rate)
		end = fullStart + min(fullEnd-fullStart, media.FrameAtMS(req.endMS, rate))
		if end <= start {
			return nil, handleRangeError(req.file)
		}
		sourceRate := result.SourceSampleRate
		result.StartFrame += media.FrameAtMS(req.startMS, sourceRate)
		result.EndFrame = receipt.StartFrame + min(sourceFrames, media.FrameAtMS(req.endMS, sourceRate))
		result.DurationMS = media.DurationMS(end-start, rate)
	}
	if start != fullStart || end != fullEnd {
		result.NextArgs = next
	}
	result.Path = req.output
	wav, err := window.WAVOutputRange(frames, start, end, result.SampleRate, result.Channels, mix)
	if err != nil {
		return nil, audioError(req.file, err)
	}
	if req.output == "" {
		return h.playWAV(result, wav)
	}
	return writeListenWAV(result, wav)
}

func (h audioHandles) playbackWindow(r playbackReceipt, handle string) (media.Window, string, *commandError) {
	if r.PreviewDigest != "" {
		window, diagnostic := h.auditionWindow(r, handle)
		return window, "", diagnostic
	}
	if r.isReviewPage() {
		p, source, diagnostic := r.resolveReviewSource(handle)
		if diagnostic != nil {
			return media.Window{}, "", diagnostic
		}
		defer p.Close()
		span := project.ReviewSpan{StartFrame: r.StartFrame, EndFrame: r.EndFrame}
		wav, mix, err := p.PrepareReviewAudio(source, span)
		if err != nil {
			return media.Window{}, "", reviewError(source.Ref, err)
		}
		frames := ((r.EndFrame-r.StartFrame)*media.CompactRate + r.SourceSampleRate - 1) / r.SourceSampleRate
		window, err := media.ReadWindowFrom(bytes.NewReader(wav), r.Label, func(int64) (int64, int64) {
			return 0, frames
		})
		if err != nil || window.SampleRate != media.CompactRate || window.Channels != 1 || window.Frames != frames {
			return media.Window{}, "", reviewError(source.Ref, project.ErrReviewCache)
		}
		return window, mix, nil
	}
	file, label, diagnostic := r.openSource(handle)
	if diagnostic != nil {
		return media.Window{}, "", diagnostic
	}
	defer file.Close()
	var window media.Window
	var err error
	requiredEnd := r.EndFrame
	if span := r.Conversion; span != nil {
		requiredEnd = span.End
		window, _, err = media.ReadListenWindow(file, label, r.SampleRate, func(int64) (media.ListenInterval, int64, int64) {
			return *span, r.StartFrame, r.EndFrame
		})
	} else {
		window, err = media.ReadWindowFrom(file, label, func(int64) (int64, int64) {
			return r.StartFrame, r.EndFrame
		})
	}
	if err != nil || window.Digest != r.Digest || window.SampleRate != r.SourceSampleRate || window.Frames < requiredEnd {
		return media.Window{}, "", r.staleSource(handle)
	}
	return window, r.MixMethod, nil
}

func (r playbackReceipt) openSource(handle string) (*os.File, string, *commandError) {
	path := string(r.Source)
	if r.TakeRef == "" {
		file, err := media.OpenAudio(path)
		if err != nil {
			return nil, "", staleAudioSource(handle)
		}
		return file, path, nil
	}
	p, source, diagnostic := r.resolveReviewSource(handle)
	if diagnostic != nil {
		return nil, "", diagnostic
	}
	defer p.Close()
	file, err := p.OpenReviewSource(source)
	if err != nil {
		return nil, "", r.staleSource(handle)
	}
	return file, source.Ref, nil
}

func (r playbackReceipt) resolveReviewSource(handle string) (*project.Project, project.ReviewSource, *commandError) {
	p, err := project.Resolve(string(r.Source))
	if err != nil {
		return nil, project.ReviewSource{}, r.staleSource(handle)
	}
	if p.ID() != r.Project {
		p.Close()
		return nil, project.ReviewSource{}, r.staleSource(handle)
	}
	if err := p.PrepareCatalog(); err != nil {
		p.Close()
		return nil, project.ReviewSource{}, projectError(err)
	}
	id, source, err := p.ShowPlaybackSource(r.TakeRef)
	if err != nil || id.Project != r.Project || source.Digest != r.Digest || source.SampleRate != r.SourceSampleRate {
		p.Close()
		return nil, project.ReviewSource{}, r.staleSource(handle)
	}
	return p, source, nil
}

func (r playbackReceipt) staleSource(ref string) *commandError {
	if r.TakeRef != "" {
		return staleTakeSource(r.TakeRef)
	}
	return staleAudioSource(ref)
}

func staleTakeSource(ref string) *commandError {
	if strings.HasPrefix(ref, project.DeliveryPrefix) {
		return &commandError{Code: "STALE_AUDIO_SOURCE", Message: "The saved delivery WAV is unavailable or damaged.", Hint: "Restore the retained master from an intact copy or run cue render program.", Subject: ref}
	}
	if strings.HasPrefix(ref, project.SoundPrefix) {
		return &commandError{Code: "STALE_AUDIO_SOURCE", Message: "The saved sound WAV is unavailable or damaged.", Hint: "Restore the retained sound WAV from an intact copy.", Subject: ref}
	}
	if strings.HasPrefix(ref, project.EditPrefix) {
		return &commandError{Code: "STALE_AUDIO_SOURCE", Message: "The saved edit or its original recording is unavailable or damaged.", Hint: "Restore the saved edit WAV and its retained original recording from intact copies.", Subject: ref}
	}
	return &commandError{Code: "STALE_AUDIO_SOURCE", Message: "The retained original for this take is unavailable or damaged.", Hint: "Restore the original bytes for the take and run cue check on its scene.", Subject: ref}
}

func staleAudioSource(ref string) *commandError {
	return &commandError{Code: "STALE_AUDIO_SOURCE", Message: "The original audio bytes are unavailable at the source path.", Hint: "Restore the original source file or run cue listen again on the intended file.", Subject: ref}
}

func handleRangeError(ref string) *commandError {
	return &commandError{Code: "INVALID_LISTEN_RANGE", Message: "The selected range is empty or exceeds the handle duration.", Hint: "Run cue show HANDLE for the clip duration and choose a nonempty range relative to the clip start.", Subject: ref}
}

func handleStoreError() *commandError {
	return &commandError{Code: "AUDIO_HANDLE_STORE_FAILED", Message: "Cue could not save the audio handle.", Hint: "Set XDG_CACHE_HOME to an absolute writable directory or use --out with a fresh WAV path."}
}
