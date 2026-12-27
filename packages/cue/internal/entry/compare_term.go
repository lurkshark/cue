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

const compareTermUsage = "cue [--project DIR] compare --term TEXT [--delivery|--take take:ID] [--at SCENE:CUE:START_MS:END_MS ...] [--page N|--out FILE]"

type compareTermRequest struct {
	term, output string
	take         string
	selectors    []project.ComparisonSelector
	query        []string
	page         int64
	delivery     bool
}

func parseCompareTerm(args []string) (compareTermRequest, *commandError) {
	invalid := func(message string) (compareTermRequest, *commandError) {
		return compareTermRequest{}, &commandError{Code: "USAGE", Message: message, Hint: "Use " + compareTermUsage + "."}
	}
	if len(args) == 0 || strings.HasPrefix(args[0], "--") {
		return invalid("Supply a term to compare.")
	}
	req := compareTermRequest{term: args[0], page: 1, query: []string{"compare", "--term", args[0]}}
	seenPage := false
	for args = args[1:]; len(args) > 0; {
		flag := args[0]
		if flag == "--delivery" {
			if req.delivery || req.take != "" {
				return invalid("Supply either --delivery or --take once.")
			}
			req.delivery = true
			req.query = append(req.query, flag)
			args = args[1:]
			continue
		}
		if len(args) < 2 || args[1] == "" || strings.HasPrefix(args[1], "--") {
			return invalid("Supply a value for " + flag + ".")
		}
		value := args[1]
		args = args[2:]
		switch flag {
		case "--take":
			if req.delivery || req.take != "" || !strings.HasPrefix(value, project.TakePrefix) {
				return invalid("Supply --take take:ID once for a retained performance.")
			}
			req.take = value
			req.query = append(req.query, flag, value)
		case "--at":
			parts := strings.Split(value, ":")
			if len(parts) == 5 && strings.HasPrefix(value, project.ScenePrefix) {
				parts = parts[1:]
			}
			if len(parts) != 4 || parts[0] == "" || parts[1] == "" {
				return invalid(fmt.Sprintf("Invalid scene, cue, and range selector %q.", value))
			}
			start, startErr := strconv.ParseInt(parts[2], 10, 64)
			end, endErr := strconv.ParseInt(parts[3], 10, 64)
			if startErr != nil || endErr != nil {
				return invalid("Use whole milliseconds with 0 <= START_MS < END_MS.")
			}
			req.selectors = append(req.selectors, project.ComparisonSelector{
				ComparisonLine: project.ComparisonLine{Scene: project.ScenePrefix + parts[0], Cue: parts[1]},
				StartMS:        start, EndMS: end,
			})
			req.query = append(req.query, flag, value)
		case "--page":
			if seenPage || req.output != "" {
				return invalid("Supply either --page or --out once.")
			}
			seenPage = true
			var err error
			req.page, err = strconv.ParseInt(value, 10, 64)
			if err != nil || req.page < 1 {
				return compareTermRequest{}, invalidReelPage()
			}
		case "--out":
			if seenPage || req.output != "" {
				return invalid("Supply either --page or --out once.")
			}
			req.output = value
		default:
			return invalid(fmt.Sprintf("Unknown term comparison argument %q.", flag))
		}
	}
	if !req.delivery {
		for _, selector := range req.selectors {
			if selector.StartMS < 0 || selector.EndMS <= selector.StartMS {
				return invalid("Use whole milliseconds with 0 <= START_MS < END_MS.")
			}
		}
	}
	return req, nil
}

type termReelSkip struct {
	project.ComparisonLine
	Occurrence int    `json:"occurrence"`
	Reason     string `json:"reason"`
}

type termReelResult struct {
	batchResult
	project.TermVariants
	Matches []project.TermMatch `json:"matches"`
	Skipped []termReelSkip      `json:"skipped"`
}

func (handles audioHandles) compareTerm(override string, args []string) (any, *commandError) {
	req, diagnostic := parseCompareTerm(args)
	if diagnostic != nil {
		return nil, diagnostic
	}
	p, diagnostic := resolveProject(override)
	if diagnostic != nil {
		return nil, diagnostic
	}
	defer p.Close()
	var comparison project.TermComparison
	var err error
	if req.delivery {
		comparison, err = p.CompareDeliveryTerm(req.term, req.selectors)
	} else {
		comparison, err = p.CompareTerm(req.term, req.selectors, req.take)
	}
	if err != nil {
		var problem *project.SceneProblem
		switch {
		case errors.Is(err, project.ErrTermSelector) && errors.As(err, &problem):
			hint := "Use --at once for an active cue with one matching occurrence and a selected performance take."
			if req.delivery {
				hint = "Use --at once for an active cue with one matching occurrence and offsets within its delivery chapter."
			}
			return nil, &commandError{Code: "INVALID_TERM_SELECTOR", Message: err.Error(), Subject: problem.Subject, Hint: hint}
		case errors.Is(err, project.ErrInvalidTerm):
			return nil, readingError(req.term, err)
		case errors.Is(err, project.ErrTakeMissing), errors.Is(err, project.ErrTakeID):
			diagnostic := projectCommandError(err)
			diagnostic.Subject = req.take
			return nil, diagnostic
		default:
			if req.delivery {
				if errors.Is(err, project.ErrMixArtifactStore) {
					return nil, staleTakeSource(comparison.Source.Ref)
				}
				return nil, projectCommandError(err)
			}
			return nil, comparisonError(err)
		}
	}

	identity, source, matches := comparison.Identity, comparison.Source, comparison.Matches
	reel := media.Reel{Rate: media.CompactRate, Channels: 1}
	if req.output != "" {
		reel.Rate, reel.Channels = media.StereoRate, 2
	}
	result := termReelResult{
		batchResult: batchResult{Identity: &identity, SampleRate: reel.Rate, Channels: reel.Channels, Index: []reelIndexEntry{},
			Guidance: "Judge the reading by ear. Recording a pronunciation decision is a separate action."},
		TermVariants: comparison.TermVariants, Matches: matches, Skipped: []termReelSkip{},
	}
	index := make([]reelIndexEntry, 0, len(matches))
	for _, match := range matches {
		clip, reason := termReelClip(p, &reel, source, match)
		if reason == "" {
			index = append(index, clip)
		} else {
			result.Skipped = append(result.Skipped, termReelSkip{
				ComparisonLine: project.ComparisonLine{Scene: match.Scene, Cue: match.Cue},
				Occurrence:     match.Occurrence, Reason: reason,
			})
		}
	}
	if len(result.Skipped) > 0 && req.delivery {
		result.Guidance += " Review the saved delivery and retry with --at SCENE:CUE:START_MS:END_MS using offsets within the rendered chapter for a cue with one occurrence."
	} else if len(result.Skipped) > 0 {
		result.Guidance += " Inspect the selected take with cue review REF or cue listen REF, then retry with --at SCENE:CUE:START_MS:END_MS for a cue with one occurrence. Use cue listen REF START_MS END_MS for individual occurrences in repeated cues."
	}
	if reel.Frames == 0 {
		if req.page != 1 {
			return nil, invalidReelPage()
		}
		if len(matches) == 0 {
			result.Guidance = "Check the phrase and its case with cue terms --find TEXT."
		}
		return result, nil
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
	return handles.termReelPage(result, reel, index, scopedArgs(override, req.query...), req.page)
}

func termReelClip(p *project.Project, reel *media.Reel, source project.ReviewSource, match project.TermMatch) (reelIndexEntry, string) {
	if match.Ref == "" {
		return reelIndexEntry{}, "The scene needs a selected performance take. Use cue status SCENE to check its readiness."
	}
	var window media.Window
	var start, end int64
	var err error
	if source.Ref != "" {
		if len(match.ResultWindows) != 1 {
			return reelIndexEntry{}, "The saved delivery has no intact confirmed range for this occurrence. Supply chapter offsets with --at."
		}
		span := match.ResultWindows[0]
		start, end = span.StartFrame, span.EndFrame
		window, err = p.ReadReviewExcerpt(source, func(int64) (int64, int64) { return start, end })
		if err != nil {
			return reelIndexEntry{}, "The delivery WAV is unavailable or damaged. Restore the master or run cue render program."
		}
	} else {
		if match.TranscriptRange == nil {
			return reelIndexEntry{}, "The occurrence has no usable timing."
		}
		window, err = p.ReadTakeExcerpt(match.Take, func(rate int64) (int64, int64) {
			return media.FrameAtMS(match.StartMS, rate), media.FrameAtMS(match.EndMS, rate)
		})
		if err != nil {
			return reelIndexEntry{}, "The selected performance audio is unavailable or damaged. Restore the original and run cue check SCENE."
		}
		var valid bool
		start, end, valid = window.WindowAtMS(match.StartMS, match.EndMS)
		if !valid {
			return reelIndexEntry{}, "The occurrence range selects no audio in the take."
		}
	}
	speaker := match.Voice
	if speaker == "" {
		speaker = "uncast"
	}
	label := fmt.Sprintf("%s · %s · %s · occurrence %d (%s)", match.Scene, match.Cue, speaker, match.Occurrence, match.Timing)
	reel.Append(window, end-start)
	return reelIndexEntry{Label: label, SourceDigest: window.Digest,
		reelCoordinates: &reelCoordinates{window.SampleRate, start, end}}, ""
}

func (handles audioHandles) termReelPage(result termReelResult, reel media.Reel, index []reelIndexEntry, query []string, number int64) (any, *commandError) {
	const pageFrames = 10 * media.CompactRate
	for start, page := 0, int64(1); start < reel.Frames; page++ {
		result.Page, result.ReelStartFrame, result.AudioURL = page, start, wavDataURL
		describePage := func(end int) {
			result.ReelEndFrame = end
			result.Index = batchPageIndex(reel, index, start, end)
			result.NextArgs = nil
			if end < reel.Frames {
				result.NextArgs = reelPageArgs(query, page+1)
			}
		}
		end := reelPageEnd(start, min(start+pageFrames, reel.Frames), func(end int) bool {
			describePage(end)
			return fitsListenBudget(reelInlineLimit, result, base64.StdEncoding.EncodedLen(reel.WAVSize(end-start)))
		})
		if end == start {
			return nil, reelSizeError("Use --out to save the complete WAV, or compare a longer phrase with fewer matches.")
		}
		if page == number {
			describePage(end)
			wav, err := reel.WAV(start, end)
			if err != nil {
				return nil, audioError("term comparison", err)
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
