package entry

import (
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"

	"github.com/lurkshark/cue/packages/cue/internal/media"
	"github.com/lurkshark/cue/packages/cue/internal/project"
)

const windowsUsage = "cue [--project DIR] windows FILE|REF [--endings|--events|--tones|--attacks|--sound SAMPLE]"

type windowsRequest struct {
	source, mode, sample string
}

func parseWindows(args []string) (windowsRequest, *commandError) {
	invalid := &commandError{Code: "USAGE", Message: "Supply one file or take:ID and at most one focus mode.", Hint: "Use " + windowsUsage + "."}
	if len(args) == 0 || args[0] == "" || strings.HasPrefix(args[0], "--") {
		return windowsRequest{}, invalid
	}
	req := windowsRequest{source: args[0]}
	switch len(args) {
	case 1:
		return req, nil
	case 2:
		switch args[1] {
		case "--endings", "--events", "--tones", "--attacks":
			req.mode = strings.TrimPrefix(args[1], "--")
			return req, nil
		}
	case 3:
		if args[1] == "--sound" && args[2] != "" && !strings.HasPrefix(args[2], "--") {
			req.mode, req.sample = "sound", args[2]
			return req, nil
		}
	}
	return windowsRequest{}, invalid
}

type windowsResult struct {
	*project.Identity
	Ref      string `json:"ref,omitempty"`
	Digest   string `json:"digest"`
	Guidance string `json:"guidance"`
}

type windowsPlanEntry struct {
	media.AnalysisSpan
	Label string `json:"label"`
	File  string `json:"file,omitempty"`
	Ref   string `json:"ref,omitempty"`
}

type windowsCandidate struct {
	media.AnalysisSpan
	Label      string   `json:"label"`
	ListenArgs []string `json:"listen_args"`
	Score      *float64 `json:"score,omitempty"`
	Uncertain  *bool    `json:"uncertain,omitempty"`
}

func windows(override string, args []string) (any, *commandError) {
	req, diagnostic := parseWindows(args)
	if diagnostic != nil {
		return nil, diagnostic
	}
	var sample media.SoundSample
	if req.sample != "" {
		var err error
		sample, err = media.ReadSoundSample(req.sample)
		if errors.Is(err, media.ErrSilentAudio) {
			return nil, &commandError{Code: "SILENT_AUDIO", Message: "The sound sample has no nonzero samples.",
				Subject: req.sample, Hint: "Choose a sample containing the sound and use cue probe to check its peak."}
		}
		if err != nil {
			return nil, audioError(req.sample, err)
		}
	}

	var result windowsResult
	var take project.Take
	var file *os.File
	var err error
	var scope string
	if strings.HasPrefix(req.source, project.TakePrefix) {
		p, diagnostic := resolveProject(override)
		if diagnostic != nil {
			return nil, diagnostic
		}
		defer p.Close()
		id, takes, err := p.ReelTakes([]string{req.source})
		if err != nil {
			return nil, projectError(err)
		}
		take = takes[req.source]
		result.Identity, result.Ref, scope = &id, take.Ref, p.RootPath()
		file, err = p.OpenTakeOriginal(take)
		if err != nil {
			return nil, staleTakeSource(take.Ref)
		}
	} else {
		file, err = media.OpenAudio(req.source)
		if err != nil {
			return nil, audioError(req.source, err)
		}
	}
	defer file.Close()

	readError := func(err error) *commandError {
		if take.Ref != "" {
			return staleTakeSource(take.Ref)
		}
		return audioError(req.source, err)
	}
	var duration int64
	var spans []media.AnalysisSpan
	var matches []media.SoundMatch
	switch req.mode {
	case "":
		track, err := media.ReadWindowFrom(file, req.source, func(int64) (int64, int64) { return 0, 0 })
		if err != nil {
			return nil, readError(err)
		}
		result.Digest, duration = track.Digest, track.DurationMS
	case "sound":
		search, err := sample.Search(file, req.source)
		if err != nil {
			return nil, readError(err)
		}
		result.Digest, duration, matches = search.Digest, search.DurationMS, search.Matches
	default:
		track, err := media.InspectAnalysisSource(file, req.source)
		if err != nil {
			return nil, readError(err)
		}
		spans, err = track.ListeningSpans(req.mode)
		if err != nil {
			return nil, readError(err)
		}
		result.Digest, err = media.Digest(file)
		if err != nil {
			return nil, readError(err)
		}
		duration = track.DurationMS
	}
	if take.Ref != "" && result.Digest != take.Digest {
		return nil, staleTakeSource(take.Ref)
	}
	if req.mode == "" {
		if duration == 0 {
			return nil, &commandError{Code: "EMPTY_AUDIO", Message: "The recording contains no audio frames.",
				Subject: req.source, Hint: "Choose a recording with at least one audio frame."}
		}
		return windowsPlan(result, req.source, scope, duration), nil
	}
	return windowsFocus(result, req, scope, duration, spans, matches), nil
}

func windowsPlan(result windowsResult, source, scope string, duration int64) any {
	const widthMS, strideMS = 20000, 18000
	var plan []windowsPlanEntry
	for start := int64(0); start < duration; start += strideMS {
		end := min(start+widthMS, duration)
		entry := windowsPlanEntry{AnalysisSpan: media.AnalysisSpan{StartMS: start, EndMS: end},
			Label: fmt.Sprintf("Coverage window %d", len(plan)+1), Ref: result.Ref}
		if entry.Ref == "" {
			entry.File = source
		}
		plan = append(plan, entry)
		if end == duration {
			break
		}
	}
	result.Guidance = "Supply the plan array on stdin to cue listen --batch -. Resupply the same array for each page."
	return struct {
		windowsResult
		Plan     []windowsPlanEntry `json:"plan"`
		NextArgs []string           `json:"next_args"`
	}{result, plan, scopedArgs(scope, "listen", "--batch", "-")}
}

func windowsFocus(result windowsResult, req windowsRequest, scope string, duration int64, spans []media.AnalysisSpan, matches []media.SoundMatch) any {
	names := map[string]string{"endings": "Ending", "events": "Event", "tones": "Tone", "attacks": "Attack", "sound": "Sound match"}
	const contextMS = 350
	candidates := make([]windowsCandidate, 0, len(spans)+len(matches))
	candidate := func(span media.AnalysisSpan) windowsCandidate {
		start, end := max(0, span.StartMS-contextMS), min(duration, span.EndMS+contextMS)
		return windowsCandidate{AnalysisSpan: span, Label: fmt.Sprintf("%s candidate %d", names[req.mode], len(candidates)+1),
			ListenArgs: scopedArgs(scope, "listen", req.source, strconv.FormatInt(start, 10), strconv.FormatInt(end, 10), "--compact")}
	}
	for _, span := range spans {
		candidates = append(candidates, candidate(span))
	}
	for _, match := range matches {
		item := candidate(match.AnalysisSpan)
		item.Score, item.Uncertain = &match.Score, &match.Uncertain
		candidates = append(candidates, item)
	}
	result.Guidance = "Audition each candidate with listen_args and check its surrounding audio by ear. Follow any next_args from listen to hear the rest of a longer excerpt."
	if req.mode == "sound" {
		result.Guidance += " Similarity scores rank possible occurrences. Confirm the sound by ear before choosing a placement or an editorial action."
	}
	return struct {
		windowsResult
		Count      int                `json:"count"`
		Candidates []windowsCandidate `json:"candidates"`
	}{result, len(candidates), candidates}
}
