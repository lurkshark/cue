package entry

import (
	"encoding/base64"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/lurkshark/cue/packages/cue/internal/media"
	"github.com/lurkshark/cue/packages/cue/internal/project"
)

const compareUsage = "cue [--project DIR] compare VOICE [SCENE:CUE[:START_MS:END_MS] ...] [--page N] [--level-match]"

type compareRequest struct {
	voice      string
	selectors  []project.ComparisonSelector
	query      []string
	page       int64
	levelMatch bool
}

func parseCompare(args []string) (compareRequest, *commandError) {
	invalid := func(message string) (compareRequest, *commandError) {
		return compareRequest{}, &commandError{Code: "USAGE", Message: message, Hint: "Use " + compareUsage + "."}
	}
	if len(args) == 0 || args[0] == "" || strings.HasPrefix(args[0], "--") {
		return invalid("Choose a voice ID or voice:ID.")
	}
	req := compareRequest{voice: args[0], page: 1, query: []string{"compare", args[0]}}
	seenPage := false
	for args = args[1:]; len(args) != 0; {
		arg := args[0]
		args = args[1:]
		switch arg {
		case "--page":
			if seenPage || len(args) == 0 {
				return invalid("Supply --page N once with a page number.")
			}
			seenPage = true
			var err error
			req.page, err = strconv.ParseInt(args[0], 10, 64)
			if err != nil || req.page < 1 {
				return compareRequest{}, invalidReelPage()
			}
			args = args[1:]
		case "--level-match":
			if req.levelMatch {
				return invalid("Supply --level-match once.")
			}
			req.levelMatch = true
			req.query = append(req.query, arg)
		default:
			parts := strings.Split(strings.TrimPrefix(arg, project.ScenePrefix), ":")
			if len(parts) != 2 && len(parts) != 4 || parts[0] == "" || parts[1] == "" || strings.HasPrefix(arg, "--") {
				return invalid(fmt.Sprintf("Invalid scene and cue selector %q.", arg))
			}
			selector := project.ComparisonSelector{
				ComparisonLine: project.ComparisonLine{Scene: project.ScenePrefix + parts[0], Cue: parts[1]},
			}
			if len(parts) == 4 {
				start, startErr := strconv.ParseInt(parts[2], 10, 64)
				end, endErr := strconv.ParseInt(parts[3], 10, 64)
				if startErr != nil || endErr != nil || start < 0 || end <= start {
					return invalid("Use whole milliseconds with 0 <= START_MS < END_MS.")
				}
				selector.StartMS, selector.EndMS = start, end
			}
			req.selectors = append(req.selectors, selector)
			req.query = append(req.query, arg)
		}
	}
	return req, nil
}

type comparisonClip struct {
	reelIndexEntry
	Ref      string `json:"ref,omitempty"`
	Scene    string `json:"scene,omitempty"`
	Cue      string `json:"cue,omitempty"`
	Timing   string `json:"timing,omitempty"`
	AudioURL string `json:"audio_url"`
	*media.PreviewLevels
}

type compareResult struct {
	project.Identity
	Ref        string                   `json:"ref"`
	Character  string                   `json:"character,omitempty"`
	FishID     string                   `json:"fish_id,omitempty"`
	Page       int64                    `json:"page"`
	SampleRate int                      `json:"sample_rate"`
	Channels   int                      `json:"channels"`
	Clips      []comparisonClip         `json:"clips"`
	Unresolved []project.ComparisonLine `json:"unresolved"`
	Skipped    []project.ComparisonSkip `json:"skipped"`
	NextArgs   []string                 `json:"next_args,omitempty"`
}

func (handles audioHandles) compareVoice(p *project.Project, override string, req compareRequest) (any, *commandError) {
	comparison, err := p.CompareVoice(req.voice, req.selectors)
	if err != nil {
		return nil, comparisonError(err)
	}
	reel := media.Reel{Rate: media.CompactRate, Channels: 1}
	clips := make([]comparisonClip, 0, len(comparison.Excerpts))
	for _, excerpt := range comparison.Excerpts {
		reel.Append(excerpt.Window, excerpt.EndFrame-excerpt.StartFrame)
		clip := comparisonClip{
			reelIndexEntry: reelIndexEntry{Label: excerpt.Label, SourceDigest: excerpt.Digest},
			Ref:            excerpt.Ref, Scene: excerpt.Scene, Cue: excerpt.Cue, Timing: excerpt.Timing, AudioURL: wavDataURL,
		}
		if excerpt.Ref != "" {
			clip.reelCoordinates = &reelCoordinates{excerpt.Window.SampleRate, excerpt.StartFrame, excerpt.EndFrame}
		}
		clips = append(clips, clip)
	}
	result := compareResult{Identity: comparison.Identity, Ref: comparison.Voice.Ref, Character: comparison.Voice.Character,
		FishID: comparison.Voice.FishID, SampleRate: reel.Rate, Channels: reel.Channels}
	return handles.comparisonPage(result, reel, clips, comparison, scopedArgs(override, req.query...), req)
}

func (handles audioHandles) comparisonPage(result compareResult, reel media.Reel, clips []comparisonClip, comparison project.VoiceComparison, query []string, req compareRequest) (any, *commandError) {
	const pageFrames = 10 * media.CompactRate
	unresolved, skipped := comparison.Unresolved, comparison.Skipped
	if unresolved == nil {
		unresolved = []project.ComparisonLine{}
	}
	start, line, skip := 0, 0, 0
	for page := int64(1); page == 1 || start < reel.Frames || line < len(unresolved) || skip < len(skipped); page++ {
		start = reel.NextClipFrame(start)
		result.Page = page
		fits := func(end, lineEnd, skipEnd int) bool {
			payload := 0
			spans := reel.Slices(start, end)
			result.Clips = make([]comparisonClip, 0, len(spans))
			for _, span := range spans {
				clip := clips[span.Clip]
				clip.reelIndexEntry = clip.portion(reel, span)
				result.Clips = append(result.Clips, clip)
				payload += base64.StdEncoding.EncodedLen(reel.WAVSize(span.End - span.Start))
				if req.levelMatch {
					payload += 96 // Room for both encoded level values and field names.
				}
			}
			result.Unresolved = unresolved[line:lineEnd]
			result.Skipped = skipped[skip:skipEnd]
			result.NextArgs = nil
			if end < reel.Frames || lineEnd < len(unresolved) || skipEnd < len(skipped) {
				result.NextArgs = reelPageArgs(query, page+1)
			}
			return fitsListenBudget(reelInlineLimit, result, payload)
		}

		end := reelPageEnd(start, min(start+pageFrames, reel.Frames), func(end int) bool {
			return fits(end, line, skip)
		})
		if end == start && start < reel.Frames {
			return nil, reelSizeError("Choose fewer comparison selectors or shorter IDs.")
		}
		lineEnd := reelPageEnd(line, len(unresolved), func(lineEnd int) bool {
			return fits(end, lineEnd, skip)
		})
		skipEnd := reelPageEnd(skip, len(skipped), func(skipEnd int) bool {
			return fits(end, lineEnd, skipEnd)
		})
		if !fits(end, lineEnd, skipEnd) || (end == start && lineEnd == line && skipEnd == skip &&
			(line < len(unresolved) || skip < len(skipped))) {
			return nil, reelSizeError("Choose fewer comparison selectors or shorter IDs.")
		}
		if page == req.page {
			for i, span := range reel.Slices(start, end) {
				wav, err := reel.ClipWAV(span)
				if err != nil {
					return nil, audioError(result.Ref, err)
				}
				if req.levelMatch {
					gain, err := reel.MatchGain(span.Clip)
					if err != nil {
						return nil, audioError(result.Ref, err)
					}
					result.Clips[i].PreviewLevels = media.ApplyPreviewGain(wav, gain)
				}
				saved, problem := handles.savePlayback(wav)
				if problem != nil {
					return nil, problem
				}
				result.Clips[i].AudioURL = saved
			}
			return result, nil
		}
		start, line, skip = end, lineEnd, skipEnd
	}
	return nil, invalidReelPage()
}

func comparisonError(err error) *commandError {
	var problem *project.SceneProblem
	switch {
	case errors.Is(err, project.ErrReviewSource) && errors.As(err, &problem):
		return staleTakeSource(problem.Subject)
	case errors.Is(err, project.ErrComparisonRange) && errors.As(err, &problem):
		return &commandError{Code: "INVALID_LISTEN_RANGE", Message: err.Error(), Hint: "Choose a nonempty range within the selected take.", Subject: problem.Subject}
	default:
		return projectError(err)
	}
}
