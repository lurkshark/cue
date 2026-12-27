package entry

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"math"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/lurkshark/cue/packages/cue/internal/cliargs"
	"github.com/lurkshark/cue/packages/cue/internal/media"
	"github.com/lurkshark/cue/packages/cue/internal/project"
)

const (
	wavDataURL     = "data:audio/wav;base64,"
	listenGuidance = "Choose a remedy under the applicable editorial policy before correcting a defect. Approval requires a separate decision."
	listenOrigin   = "--listen-origin" // Carried by next_args when a byte cut moves START_MS.
)

type listenRequest struct {
	file, output    string
	projectOverride string
	projectRoot     string
	evidenceProject string
	evidenceRoot    string
	startMS, endMS  int64
	originMS        int64
	part, budget    int64
	stereo, compact bool
}

type listenResult struct {
	*project.Identity
	*project.EditorialPolicy
	Digest           string       `json:"digest"`
	Stage            string       `json:"stage,omitempty"`
	Clock            string       `json:"clock,omitempty"`
	SourceSampleRate int64        `json:"source_sample_rate"`
	StartFrame       int64        `json:"start_frame"`
	EndFrame         int64        `json:"end_frame"`
	DurationMS       int64        `json:"duration_ms"`
	Label            string       `json:"label"`
	SampleRate       int          `json:"sample_rate"`
	Channels         int          `json:"channels"`
	MixMethod        string       `json:"mix_method,omitempty"`
	AudioURL         string       `json:"audio_url,omitempty"`
	Path             string       `json:"path,omitempty"`
	NextArgs         []string     `json:"next_args,omitempty"`
	Guidance         string       `json:"guidance"`
	IssueReport      *issueReport `json:"issue_report,omitempty"`
	conversion       *media.ListenInterval
}

func parseListen(args []string) (listenRequest, *commandError) {
	invalid := func(message string) (listenRequest, *commandError) {
		return listenRequest{}, &commandError{Code: "USAGE", Message: message, Hint: "Run cue help listen for usage."}
	}
	if len(args) == 0 || args[0] == "" {
		return invalid("Listen requires a file path, a take, edit, sound, mix, or proposal reference, or an audio handle.")
	}
	req := listenRequest{file: args[0], part: 1}
	args = args[1:]
	if len(args) > 0 && !strings.HasPrefix(args[0], "--") {
		if len(args) < 2 {
			return invalid("Supply both START_MS and END_MS.")
		}
		start, startErr := strconv.ParseInt(args[0], 10, 64)
		end, endErr := strconv.ParseInt(args[1], 10, 64)
		if startErr != nil || endErr != nil || start < 0 || end <= start {
			return invalid("Use whole milliseconds with 0 <= START_MS < END_MS.")
		}
		req.startMS, req.endMS = start, end
		args = args[2:]
	}
	req.originMS = req.startMS
	seen := make(map[string]bool)
	for len(args) != 0 {
		flag := args[0]
		args = args[1:]
		if seen[flag] {
			return invalid("Supply each listen flag once.")
		}
		seen[flag] = true
		switch flag {
		case "--compact", "--stereo":
			req.stereo = flag == "--stereo"
			req.compact = flag == "--compact"
		case cliargs.EvidenceFrom:
			if len(args) < 2 || args[0] == "" || args[1] == "" || !project.IsRetainedPlaybackRef(req.file) {
				return invalid("Supply the project ID and directory recorded with a retained audio citation.")
			}
			req.evidenceProject, req.evidenceRoot, args = args[0], args[1], args[2:]
		case listenOrigin, "--part", "--max-bytes", "--out":
			if len(args) == 0 || args[0] == "" || strings.HasPrefix(args[0], "--") {
				return invalid("Supply a value for " + flag + ".")
			}
			value := args[0]
			args = args[1:]
			if flag == "--out" {
				req.output = value
				continue
			}
			n, err := strconv.ParseInt(value, 10, 64)
			if flag == listenOrigin {
				if err != nil || n < 0 || n >= req.startMS {
					return invalid("The original listen start must precede the continuation start.")
				}
				req.originMS = n
				continue
			}
			if err != nil || n <= 0 {
				return invalid("Use a positive integer for " + flag + ".")
			}
			if flag == "--part" {
				req.part = n
			} else {
				req.budget = n
			}
		default:
			return invalid("Unknown listen argument " + strconv.Quote(flag) + ".")
		}
	}
	if seen["--compact"] && seen["--stereo"] {
		return invalid("Choose one of --compact or --stereo.")
	}
	if strings.HasPrefix(req.file, audioHandlePrefix) && (seen["--compact"] || seen["--stereo"] || seen["--part"] || seen["--max-bytes"] || seen[listenOrigin]) {
		return invalid("Audio handles already select a playback interval and format. Supply an optional range or --out FILE.")
	}
	return req, nil
}

func (r listenRequest) args() []string {
	args := []string{"listen", r.file}
	if r.endMS != 0 {
		args = append(args, strconv.FormatInt(r.startMS, 10), strconv.FormatInt(r.endMS, 10))
	}
	if r.stereo {
		args = append(args, "--stereo")
	}
	if r.part > 1 {
		args = append(args, "--part", strconv.FormatInt(r.part, 10))
	}
	if r.output != "" {
		args = append(args, "--out", r.output)
	}
	if r.budget != 0 {
		args = append(args, "--max-bytes", strconv.FormatInt(r.budget, 10))
	}
	if r.originMS != r.startMS {
		args = append(args, listenOrigin, strconv.FormatInt(r.originMS, 10))
	}
	if r.evidenceProject != "" {
		args = append(args, cliargs.EvidenceFrom, r.evidenceProject, r.evidenceRoot)
	}
	return scopedArgs(r.projectOverride, args...)
}

func (r listenRequest) bounds(rate int64) (interval media.ListenInterval, start, end int64) {
	interval = media.ListenInterval{Start: media.FrameAtMS(r.originMS, rate), End: math.MaxInt64}
	if r.endMS != 0 {
		interval.End = media.FrameAtMS(r.endMS, rate)
	}
	span := 20 * rate
	if r.stereo {
		span = 3500 * rate / 1000
	}
	start = media.FrameAtMS(r.startMS, rate)
	if r.part-1 > (math.MaxInt64-start)/span {
		return interval, math.MaxInt64, math.MaxInt64
	}
	start += (r.part - 1) * span
	end = start + min(span, math.MaxInt64-start)
	return interval, start, max(start, min(end, interval.End))
}

func listen(args []string, override string, handles audioHandles) (any, *commandError) {
	req, diagnostic := parseListen(args)
	if diagnostic != nil {
		return nil, diagnostic
	}
	if strings.HasPrefix(req.file, audioHandlePrefix) {
		req.projectOverride = override
		return handles.export(req)
	}
	if strings.HasPrefix(req.file, project.ProposalPrefix) {
		return listenProposal(req, override, handles)
	}
	var window media.Window
	var identity *project.Identity
	var policy *project.EditorialPolicy
	var report *issueReport
	label := filepath.Base(req.file)
	var stage, mix string
	rate, channels := media.CompactRate, 1
	if req.stereo {
		rate, channels = media.StereoRate, 2
	}
	if project.IsRetainedPlaybackRef(req.file) {
		p, diagnostic := req.resolvePlaybackProject(override)
		if diagnostic != nil {
			return nil, diagnostic
		}
		defer p.Close()
		id, source, err := p.ShowPlaybackSource(req.file)
		if err != nil {
			return nil, performanceError(err)
		}
		file, err := p.OpenReviewSource(source)
		if err != nil {
			return nil, staleTakeSource(req.file)
		}
		defer file.Close()
		window, mix, err = media.ReadListenWindow(file, source.Ref, rate, req.bounds)
		if err != nil || window.Digest != source.Digest || window.SampleRate != source.SampleRate ||
			window.Frames != source.Frames || window.Channels != source.Channels {
			return nil, staleTakeSource(req.file)
		}
		identity, label = &id, source.Ref
		policy = source.Policy
		if source.Stage == project.EditReviewStage || source.Stage == project.SoundStage || source.Stage == project.MixReviewStage || source.Stage == project.ProgramReviewStage || source.Stage == project.DeliveryReviewStage {
			stage = source.Stage
		}
		req.projectOverride, req.projectRoot = override, p.RootPath()
		if source.Scene != "" {
			report = newIssueReport(req.projectRoot, source.Scene, source.Ref, source.Digest)
		} else if source.Stage == project.DeliveryReviewStage {
			report = newIssueReport(req.projectRoot, "", "", "")
		}
	} else {
		file, err := media.OpenAudio(req.file)
		if err != nil {
			return nil, audioError(req.file, err)
		}
		defer file.Close()
		window, mix, err = media.ReadListenWindow(file, req.file, rate, req.bounds)
		if err != nil {
			return nil, audioError(req.file, err)
		}
	}
	interval, start, end := req.bounds(window.SampleRate)
	interval.End = min(interval.End, window.Frames)
	end = min(end, interval.End)
	if req.endMS > window.DurationMS || end <= start {
		hint := "Use cue probe to check the duration and choose a nonempty range and an available part."
		if identity != nil {
			hint = "Use cue show " + req.file + " to check the duration and choose a nonempty range and an available part."
		}
		return nil, &commandError{Code: "INVALID_LISTEN_RANGE", Message: "The selected window is empty or exceeds the source duration.", Hint: hint, Subject: req.file}
	}
	result := listenResult{
		Identity: identity, EditorialPolicy: policy, Stage: stage,
		Digest: window.Digest, SourceSampleRate: window.SampleRate,
		StartFrame: start, EndFrame: end, DurationMS: media.DurationMS(end-start, window.SampleRate),
		Label: label, SampleRate: rate, Channels: channels, MixMethod: mix,
		Guidance: listenGuidance, IssueReport: report,
		conversion: &interval,
	}
	if stage == project.ProgramReviewStage || stage == project.DeliveryReviewStage {
		result.Clock = project.ProgramReviewStage
	}
	if end < interval.End {
		next := req
		next.part++
		next.output = ""
		result.NextArgs = next.args()
	}
	if req.output != "" {
		result.Path = req.output
		if !fitsListenBudget(req.budget, result, 0) {
			return nil, listenSizeError()
		}
		wav, err := result.wav(window)
		if err != nil {
			return nil, audioError(req.file, err)
		}
		return writeListenWAV(result, wav)
	}
	return playListenPage(req, result, window, handles)
}

func (r listenRequest) resolvePlaybackProject(override string) (*project.Project, *commandError) {
	if r.evidenceProject == "" {
		return resolveProject(override)
	}
	p, _ := resolveProjectMarker(override)
	if override == "" && (p == nil || p.ID() != r.evidenceProject) {
		if p != nil {
			p.Close()
		}
		p, _ = resolveProjectMarker(r.evidenceRoot)
	}
	if p == nil || p.ID() != r.evidenceProject {
		if p != nil {
			p.Close()
		}
		return nil, &commandError{
			Code: "EVIDENCE_PROJECT_UNAVAILABLE", Subject: r.file,
			Message: "The project recorded with this audio citation is unavailable at the selected location.",
			Hint:    "Open that project in its current directory or pass its current root with --project.",
		}
	}
	if err := p.PrepareCatalog(); err != nil {
		p.Close()
		return nil, projectError(err)
	}
	return p, nil
}

func playListenPage(req listenRequest, result listenResult, window media.Window, handles audioHandles) (any, *commandError) {
	result.AudioURL = wavDataURL
	if !fitsListenBudget(req.budget, result, result.payloadBytes()) {
		if shorter, ok := shortenListen(req, result, window); ok {
			result = shorter
		} else {
			return handles.issue(req, result)
		}
	}
	wav, err := result.wav(window)
	if err != nil {
		return nil, audioError(req.file, err)
	}
	if req.budget == 0 {
		return handles.playWAV(result, wav)
	}
	result.AudioURL += base64.StdEncoding.EncodeToString(wav)
	return result, nil
}

func shortenListen(req listenRequest, result listenResult, window media.Window) (listenResult, bool) {
	rate := window.SampleRate
	// Cut only at millisecond boundaries so the next command starts at the
	// exact source frame where this part ends.
	low, high := media.FloorMS(result.StartFrame, rate)+1, media.FloorMS(result.EndFrame-1, rate)
	next := req
	next.part = 1
	if next.endMS == 0 {
		next.endMS = window.DurationMS
	}
	var best listenResult
	candidate := result
	for low <= high {
		ms := low + (high-low)/2
		next.startMS = ms
		candidate.EndFrame = media.FrameAtMS(ms, rate)
		candidate.DurationMS = media.DurationMS(candidate.EndFrame-candidate.StartFrame, rate)
		candidate.NextArgs = next.args()
		first, end := candidate.outputBounds()
		if first == end {
			low = ms + 1
		} else if fitsListenBudget(req.budget, candidate, candidate.payloadBytes()) {
			best = candidate
			low = ms + 1
		} else {
			high = ms - 1
		}
	}
	return best, best.EndFrame != 0
}

func (r listenResult) interval() media.ListenInterval {
	if r.conversion != nil {
		return *r.conversion
	}
	return media.ListenInterval{Start: r.StartFrame, End: r.EndFrame}
}

func (r listenResult) outputBounds() (start, end int64) {
	interval := r.interval()
	return interval.OutputFrame(r.StartFrame, r.SourceSampleRate, r.SampleRate),
		interval.OutputFrame(r.EndFrame, r.SourceSampleRate, r.SampleRate)
}

func (r listenResult) payloadBytes() int {
	start, end := r.outputBounds()
	return base64.StdEncoding.EncodedLen(media.WAVSize(end-start, r.Channels))
}

func (r listenResult) wav(window media.Window) ([]byte, error) {
	interval := r.interval()
	start, end := r.outputBounds()
	return window.WAVOutputRange(interval.End-interval.Start, start, end, r.SampleRate, r.Channels, r.MixMethod)
}

func fitsListenBudget(budget int64, result any, payloadBytes int) bool {
	if budget == 0 {
		return true
	}
	// Match Run's JSON encoding, including escaped metadata and the newline.
	metadata, err := json.Marshal(result)
	return err == nil && int64(len(metadata))+int64(payloadBytes)+1 <= budget
}

func writeListenWAV(result listenResult, wav []byte) (any, *commandError) {
	var err error
	if result.Stage == project.SoundStage {
		err = project.WriteAudioExport(result.Path, func(out io.Writer) error {
			_, err := out.Write(wav)
			return err
		})
	} else {
		err = media.WriteWAV(result.Path, wav)
	}
	if err != nil {
		code := "AUDIO_WRITE_FAILED"
		if errors.Is(err, fs.ErrExist) {
			code = "AUDIO_OUTPUT_EXISTS"
		}
		return nil, &commandError{Code: code, Message: err.Error(), Hint: "Choose a fresh WAV path in an existing writable directory.", Subject: result.Path}
	}
	return result, nil
}

func listenSizeError() *commandError {
	return &commandError{Code: "AUDIO_RESPONSE_TOO_LARGE", Message: "The response budget is too small for a recoverable listen result.", Hint: "Increase --max-bytes or use --out with a fresh WAV path and omit the byte limit."}
}

func (h audioHandles) playWAV(result listenResult, wav []byte) (any, *commandError) {
	saved, problem := h.savePlayback(wav)
	if problem != nil {
		return nil, problem
	}
	result.AudioURL = saved
	return result, nil
}
