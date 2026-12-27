package entry

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/lurkshark/cue/packages/cue/internal/media"
	"github.com/lurkshark/cue/packages/cue/internal/project"
)

const batchUsage = "cue listen --batch FILE|- [--page N|--out NEW.wav] [--stereo]"

type batchRequest struct {
	plan, output string
	page         int64
	stereo       bool
}

func parseBatchListen(args []string) (batchRequest, *commandError) {
	usage := func(message string) (batchRequest, *commandError) {
		return batchRequest{}, &commandError{Code: "USAGE", Message: message, Hint: "Use " + batchUsage + "."}
	}
	if len(args) == 0 || args[0] == "" || strings.HasPrefix(args[0], "--") {
		return usage("Supply a batch plan file or - for stdin.")
	}
	req := batchRequest{plan: args[0], page: 1}
	seen := map[string]bool{}
	for args = args[1:]; len(args) != 0; {
		flag := args[0]
		args = args[1:]
		if seen[flag] {
			return usage("Supply each batch flag once.")
		}
		seen[flag] = true
		switch flag {
		case "--stereo":
			req.stereo = true
		case "--page", "--out":
			if len(args) == 0 || args[0] == "" || strings.HasPrefix(args[0], "--") {
				return usage("Supply a value for " + flag + ".")
			}
			value := args[0]
			args = args[1:]
			if flag == "--out" {
				req.output = value
			} else {
				var err error
				req.page, err = strconv.ParseInt(value, 10, 64)
				if err != nil || req.page < 1 {
					return batchRequest{}, invalidReelPage()
				}
			}
		default:
			return usage(fmt.Sprintf("Unknown batch argument %q.", flag))
		}
	}
	if seen["--page"] && seen["--out"] {
		return usage("Choose one of --page or --out.")
	}
	return req, nil
}

type batchSelector struct {
	file, ref  string
	start, end int64
}

type batchEntry struct {
	label, subject string
	batchSelector
}

func batchPlan(req batchRequest, in io.Reader) ([]batchEntry, *commandError) {
	if req.plan != "-" {
		file, err := media.OpenAudio(req.plan)
		if err != nil {
			return nil, &commandError{Code: "BATCH_PLAN_READ_FAILED", Message: err.Error(), Subject: req.plan,
				Hint: "Supply a readable batch JSON file relative to your working directory or use --batch - with stdin."}
		}
		defer file.Close()
		in = file
	} else if in == nil {
		in = strings.NewReader("")
	}
	invalid := func(message string) ([]batchEntry, *commandError) {
		return nil, &commandError{Code: "INVALID_BATCH_PLAN", Message: message, Subject: req.plan,
			Hint: "Supply an ordered JSON array with label, exactly one file or take:ID ref, start_ms, and end_ms for each unique window."}
	}
	body, err := io.ReadAll(in)
	if err != nil {
		return invalid(err.Error())
	}
	if !utf8.Valid(body) {
		return invalid("The plan must be UTF-8.")
	}
	dec := json.NewDecoder(bytes.NewReader(body))
	if token, err := dec.Token(); err != nil || token != json.Delim('[') {
		return invalid("Expected a JSON array of batch entries.")
	}
	var entries []batchEntry
	seen := map[batchSelector]bool{}
	for dec.More() {
		entry, err := readBatchEntry(dec)
		if err != nil {
			return invalid(fmt.Sprintf("Entry %d: %s.", len(entries)+1, err))
		}
		if seen[entry.batchSelector] {
			return invalid(fmt.Sprintf("Entry %d repeats an earlier source and window.", len(entries)+1))
		}
		seen[entry.batchSelector] = true
		entries = append(entries, entry)
	}
	if token, err := dec.Token(); err != nil || token != json.Delim(']') || len(entries) == 0 {
		return invalid("Expected a nonempty, complete JSON array.")
	}
	if _, err := dec.Token(); err != io.EOF {
		return invalid("Expected only one JSON array.")
	}
	return entries, nil
}

func readBatchEntry(dec *json.Decoder) (batchEntry, error) {
	var entry batchEntry
	seen, err := decodeObjectFields(dec, map[string]any{
		"label": &entry.label, "file": &entry.file, "ref": &entry.ref, "start_ms": &entry.start, "end_ms": &entry.end,
	})
	if err != nil {
		return entry, err
	}
	if !seen["label"] || !seen["start_ms"] || !seen["end_ms"] || seen["file"] == seen["ref"] ||
		(seen["file"] && entry.file == "") || (seen["ref"] && !strings.HasPrefix(entry.ref, project.TakePrefix)) {
		return entry, fmt.Errorf("expected label, one nonempty file or take reference, and both time boundaries")
	}
	if entry.start < 0 || entry.end <= entry.start {
		return entry, fmt.Errorf("use whole milliseconds with 0 <= start_ms < end_ms")
	}
	entry.subject = entry.file + entry.ref
	return entry, nil
}

func decodeObjectFields(dec *json.Decoder, fields map[string]any) (map[string]bool, error) {
	if token, err := dec.Token(); err != nil || token != json.Delim('{') {
		return nil, fmt.Errorf("expected a JSON object")
	}
	seen := map[string]bool{}
	for dec.More() {
		token, err := dec.Token()
		if err != nil {
			return nil, err
		}
		field, _ := token.(string)
		dest, known := fields[field]
		if !known || seen[field] {
			return nil, fmt.Errorf("unknown or repeated key %q", field)
		}
		seen[field] = true
		var value json.RawMessage
		if err := dec.Decode(&value); err != nil {
			return nil, err
		}
		if string(value) == "null" || json.Unmarshal(value, dest) != nil {
			return nil, fmt.Errorf("invalid value for %q", field)
		}
	}
	if token, err := dec.Token(); err != nil || token != json.Delim('}') {
		return nil, fmt.Errorf("expected the end of the JSON object")
	}
	return seen, nil
}

type batchResult struct {
	*project.Identity
	Page           int64            `json:"page,omitempty"`
	SampleRate     int              `json:"sample_rate"`
	Channels       int              `json:"channels"`
	ReelStartFrame int              `json:"reel_start_frame"`
	ReelEndFrame   int              `json:"reel_end_frame"`
	Index          []reelIndexEntry `json:"index"`
	AudioURL       string           `json:"audio_url,omitempty"`
	Path           string           `json:"path,omitempty"`
	NextArgs       []string         `json:"next_args,omitempty"`
	Guidance       string           `json:"guidance"`
	IssueReport    *issueReport     `json:"issue_report,omitempty"`
}

func (handles audioHandles) listenBatch(in io.Reader, override string, args []string) (any, *commandError) {
	req, diagnostic := parseBatchListen(args)
	if diagnostic != nil {
		return nil, diagnostic
	}
	plan, diagnostic := batchPlan(req, in)
	if diagnostic != nil {
		return nil, diagnostic
	}

	var refs []string
	for _, entry := range plan {
		if entry.ref != "" {
			refs = append(refs, entry.ref)
		}
	}
	var p *project.Project
	var identity *project.Identity
	var sources map[string]project.ReviewSource
	if len(refs) != 0 || override != "" {
		p, diagnostic = resolveProject(override)
		if diagnostic != nil {
			return nil, diagnostic
		}
		defer p.Close()
		id, resolved, err := p.BatchSources(refs)
		if err != nil {
			return nil, projectError(err)
		}
		identity, sources = &id, resolved
	}

	query := scopedArgs(override, "listen", "--batch", req.plan)
	if req.stereo {
		query = append(query, "--stereo")
	}
	return handles.playBatchReel(p, identity, sources, plan, req, query)
}

func (handles audioHandles) playBatchReel(p *project.Project, identity *project.Identity, sources map[string]project.ReviewSource, plan []batchEntry, req batchRequest, query []string) (any, *commandError) {
	reel := media.Reel{Rate: media.CompactRate, Channels: 1}
	if req.stereo || req.output != "" {
		reel.Rate, reel.Channels = media.StereoRate, 2
	}
	index := make([]reelIndexEntry, 0, len(plan))
	for _, entry := range plan {
		window, diagnostic := batchWindow(p, sources, entry)
		if diagnostic != nil {
			return nil, diagnostic
		}
		start, end, valid := window.WindowAtMS(entry.start, entry.end)
		if !valid {
			return nil, invalidBatchRange(entry.subject, "The batch window is empty or exceeds the source duration.")
		}
		reel.Append(window, end-start)
		index = append(index, reelIndexEntry{Label: entry.label, SourceDigest: window.Digest,
			reelCoordinates: &reelCoordinates{window.SampleRate, start, end}})
	}

	result := batchResult{Identity: identity, SampleRate: reel.Rate, Channels: reel.Channels, Guidance: listenGuidance}
	if p != nil {
		result.IssueReport = batchIssueReport(p.RootPath(), plan, sources)
	}
	if req.output != "" {
		result.Path = req.output
		result.ReelEndFrame = reel.Frames
		result.Index = batchPageIndex(reel, index, 0, reel.Frames)
		if err := project.WriteAudioExport(req.output, reel.WriteWAV); err != nil {
			return nil, exportReelError(req.output, err)
		}
		return result, nil
	}
	partFrames := 20 * reel.Rate
	if req.stereo {
		partFrames = 3500 * reel.Rate / 1000
	}
	for start, page := 0, int64(1); start < reel.Frames; page++ {
		result.Page, result.ReelStartFrame, result.AudioURL = page, start, wavDataURL
		describePage := func(end int) {
			result.ReelEndFrame = end
			result.Index = batchPageIndex(reel, index, start, end)
			result.NextArgs, result.Guidance = nil, listenGuidance
			if end < reel.Frames {
				result.NextArgs = reelPageArgs(query, page+1)
				if req.plan == "-" {
					result.Guidance += " Supply the same JSON plan on stdin for the next page."
				}
			}
		}
		end := reelPageEnd(start, min(start+partFrames, reel.Frames), func(end int) bool {
			describePage(end)
			return fitsListenBudget(reelInlineLimit, result, base64.StdEncoding.EncodedLen(reel.WAVSize(end-start)))
		})
		if end == start {
			return nil, reelSizeError("Shorten the batch labels or use --out to save a complete WAV.")
		}
		if page == req.page {
			describePage(end)
			wav, err := reel.WAV(start, end)
			if err != nil {
				return nil, audioError(req.plan, err)
			}
			saved, problem := handles.savePlayback(wav)
			if problem != nil {
				return nil, problem
			}
			result.AudioURL = saved
			return result, nil
		}
		start = end
	}
	return nil, invalidReelPage()
}

func invalidBatchRange(subject, message string) *commandError {
	return &commandError{Code: "INVALID_LISTEN_RANGE", Message: message, Subject: subject,
		Hint: "Use cue probe FILE or cue show take:ID to check the duration and choose a nonempty range."}
}

func batchIssueReport(root string, plan []batchEntry, sources map[string]project.ReviewSource) *issueReport {
	first := sources[plan[0].ref]
	ref, digest := first.Ref, first.Digest
	for _, entry := range plan[1:] {
		source := sources[entry.ref]
		if source.Scene != first.Scene {
			return newIssueReport(root, "", "", "")
		}
		if source.Ref != first.Ref {
			ref, digest = "", ""
		}
	}
	return newIssueReport(root, first.Scene, ref, digest)
}

func batchWindow(p *project.Project, sources map[string]project.ReviewSource, entry batchEntry) (media.Window, *commandError) {
	bounds := func(rate int64) (int64, int64) {
		return media.FrameAtMS(entry.start, rate), media.FrameAtMS(entry.end, rate)
	}
	if entry.ref != "" {
		window, err := p.ReadReviewExcerpt(sources[entry.ref], bounds)
		if err != nil {
			return media.Window{}, staleTakeSource(entry.ref)
		}
		return window, nil
	}
	window, err := media.ReadWindow(entry.file, bounds)
	if err != nil {
		return media.Window{}, audioError(entry.file, err)
	}
	return window, nil
}

func batchPageIndex(reel media.Reel, index []reelIndexEntry, start, end int) []reelIndexEntry {
	spans := reel.Slices(start, end)
	entries := make([]reelIndexEntry, 0, len(spans))
	for _, span := range spans {
		entries = append(entries, index[span.Clip].portion(reel, span))
	}
	return entries
}
