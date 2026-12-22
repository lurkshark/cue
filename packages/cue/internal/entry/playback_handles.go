package entry

import (
	"crypto/rand"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"time"

	"github.com/lurkshark/cue/packages/cue/internal/media"
	"github.com/lurkshark/cue/packages/cue/internal/project"
)

const (
	audioHandlePrefix   = "audio:"
	audioHandleLifetime = time.Hour
)

var audioHandleID = regexp.MustCompile(`^[A-Z2-7]{26,64}$`)

type audioHandles struct {
	getenv func(string) string
	now    func() time.Time
}

type playbackReceipt struct {
	listenResult
	Source    []byte `json:"source"` // Keep filesystem path bytes even on systems allowing non-UTF-8 names.
	ExpiresAt int64  `json:"expires_at"`
	TakeRef   string `json:"take_ref,omitempty"` // Source is the project root for a take.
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
	reply.Guidance += " Replace <path> with a fresh WAV path."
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
	receipt := playbackReceipt{listenResult: result, Source: []byte(path), ExpiresAt: reply.ExpiresAt, TakeRef: takeRef}
	cache := h.cacheDir()
	if cache == "" || os.MkdirAll(cache, 0o700) != nil {
		return nil, handleStoreError()
	}
	name := filepath.Join(cache, id+".json")
	file, err := os.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return nil, handleStoreError()
	}
	if err := errors.Join(json.NewEncoder(file).Encode(receipt), file.Close()); err != nil {
		os.Remove(name)
		return nil, handleStoreError()
	}
	return reply, nil
}

func (h audioHandles) cacheDir() string {
	base := h.getenv("XDG_CACHE_HOME")
	if !filepath.IsAbs(base) {
		home := h.getenv("HOME")
		switch runtime.GOOS {
		case "windows":
			base = h.getenv("LOCALAPPDATA")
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
	return filepath.Join(base, "cue", "playback-handles-v1")
}

func (h audioHandles) lookup(ref string) (playbackReceipt, *commandError) {
	invalid := &commandError{Code: "INVALID_AUDIO_HANDLE", Message: "The audio handle is invalid or unknown.", Hint: "Use the complete handle from cue listen or run cue listen on the source file again.", Subject: ref}
	id := strings.TrimPrefix(ref, audioHandlePrefix)
	if !audioHandleID.MatchString(id) {
		return playbackReceipt{}, invalid
	}
	cache := h.cacheDir()
	if cache == "" {
		return playbackReceipt{}, invalid
	}
	data, err := os.ReadFile(filepath.Join(cache, id+".json"))
	var receipt playbackReceipt
	if err != nil || json.Unmarshal(data, &receipt) != nil ||
		!filepath.IsAbs(string(receipt.Source)) || len(receipt.Digest) != 64 ||
		(receipt.TakeRef != "" && (receipt.Identity == nil || !strings.HasPrefix(receipt.TakeRef, project.TakePrefix))) ||
		receipt.SourceSampleRate <= 0 || receipt.StartFrame < 0 || receipt.EndFrame <= receipt.StartFrame ||
		(receipt.SampleRate != media.StereoRate || receipt.Channels != 2) &&
			(receipt.SampleRate != media.CompactRate || receipt.Channels != 1) {
		return playbackReceipt{}, invalid
	}
	if h.now().UnixMilli() >= receipt.ExpiresAt {
		hint := "Run cue listen on the source file to obtain a new handle."
		if receipt.TakeRef != "" {
			hint = "Run cue listen on the original take reference in its project to obtain a new handle."
		}
		return playbackReceipt{}, &commandError{Code: "AUDIO_HANDLE_EXPIRED", Message: "The audio handle has expired.", Hint: hint, Subject: ref}
	}
	return receipt, nil
}

func (h audioHandles) show(ref string) (any, *commandError) {
	receipt, diagnostic := h.lookup(ref)
	if diagnostic != nil {
		return nil, diagnostic
	}
	file, _, diagnostic := receipt.openSource(ref)
	if diagnostic != nil {
		return nil, diagnostic
	}
	defer file.Close()
	digest, err := media.Digest(file)
	if err != nil || digest != receipt.Digest {
		return nil, receipt.staleSource(ref)
	}
	return struct {
		*project.Identity
		Handle       string `json:"handle"`
		Digest       string `json:"digest"`
		Stage        string `json:"stage"`
		TimeOriginMS int64  `json:"time_origin_ms"`
		DurationMS   int64  `json:"duration_ms"`
		ExpiresAt    int64  `json:"expires_at"`
	}{receipt.Identity, ref, receipt.Digest, "source", media.FloorMS(receipt.StartFrame, receipt.SourceSampleRate), receipt.DurationMS, receipt.ExpiresAt}, nil
}

func (h audioHandles) export(req listenRequest) (any, *commandError) {
	receipt, diagnostic := h.lookup(req.file)
	if diagnostic != nil {
		return nil, diagnostic
	}
	if req.output == "" {
		return nil, &commandError{Code: "USAGE", Message: "Audio handle retrieval requires --out FILE.", Hint: "Use cue help listen and choose a fresh WAV path."}
	}
	result := receipt.listenResult
	if req.endMS > receipt.DurationMS {
		return nil, handleRangeError(req.file)
	}
	file, label, diagnostic := receipt.openSource(req.file)
	if diagnostic != nil {
		return nil, diagnostic
	}
	defer file.Close()
	window, err := media.ReadWindowFrom(file, label, func(int64) (int64, int64) {
		return receipt.StartFrame, receipt.EndFrame
	})
	if err != nil || window.Digest != receipt.Digest || window.SampleRate != receipt.SourceSampleRate || window.Frames < receipt.EndFrame {
		return nil, receipt.staleSource(req.file)
	}
	frames := receipt.EndFrame - receipt.StartFrame
	fullEnd := window.OutputFrames(frames, result.SampleRate)
	start, end := 0, fullEnd
	if req.endMS != 0 {
		rate := int64(result.SampleRate)
		start = int(media.FrameAtMS(req.startMS, rate))
		end = min(fullEnd, int(media.FrameAtMS(req.endMS, rate)))
		if end <= start {
			return nil, handleRangeError(req.file)
		}
		sourceRate := result.SourceSampleRate
		result.StartFrame += media.FrameAtMS(req.startMS, sourceRate)
		result.EndFrame = receipt.StartFrame + min(frames, media.FrameAtMS(req.endMS, sourceRate))
		result.DurationMS = media.DurationMS(int64(end-start), rate)
	}
	if start != 0 || end != fullEnd {
		result.NextArgs = nil
	}
	result.Path = req.output
	wav := window.WAVRange(frames, start, end, result.SampleRate, result.Channels, result.MixMethod)
	return writeListenWAV(result, wav)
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
	p, err := project.Resolve(path)
	if err != nil {
		return nil, "", r.staleSource(handle)
	}
	defer p.Close()
	id, take, err := p.ShowTake(r.TakeRef)
	if err != nil || id.Project != r.Project || take.Digest != r.Digest {
		return nil, "", r.staleSource(handle)
	}
	file, err := p.OpenTakeOriginal(take)
	if err != nil {
		return nil, "", r.staleSource(handle)
	}
	return file, take.Ref, nil
}

func (r playbackReceipt) staleSource(ref string) *commandError {
	if r.TakeRef != "" {
		return staleTakeSource(r.TakeRef)
	}
	return staleAudioSource(ref)
}

func staleTakeSource(ref string) *commandError {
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
