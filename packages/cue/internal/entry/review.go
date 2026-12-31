package entry

import (
	"crypto/rand"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/lurkshark/cue/packages/cue/internal/media"
	"github.com/lurkshark/cue/packages/cue/internal/project"
)

const (
	reviewPageUsage      = "cue [--project DIR] review REF [--page N]"
	reviewHeardUsage     = "cue [--project DIR] review REF --heard START_MS END_MS --sha HASH --note TEXT"
	reviewWithdrawUsage  = "cue [--project DIR] review REF --withdraw OBSERVATION --reason TEXT"
	reviewDiffUsage      = "cue [--project DIR] review take:ID --diff"
	reviewExportGuidance = "Omit --out <path> from listen_args to play or replace <path> with a fresh WAV path to export. Use cue review REF --heard START_MS END_MS --sha HASH --note TEXT with the page's digest for HASH."
	reviewHeardGuidance  = "Report only the intervals you played and heard. A passed check or an exported file is not evidence of listening. To correct a wrong report, find its id in the heard result or cue history REF and run cue review REF --withdraw OBSERVATION --reason TEXT."
	firstReviewGuidance  = "For a possible defect, record the scene, time range, evidence, expectation, and what you observed. Compare a reversible edit, regeneration with revised direction, and acceptance where appropriate. Weigh quality, cost, continuity, and the risk of losing a good performance. Record the choice under the current editorial policy before acting. Approval requires a separate decision."
)

func review(p *project.Project, override string, args []string, handles audioHandles) (any, *commandError) {
	ref := args[0]
	number := int64(1)
	switch {
	case len(args) >= 2 && args[1] == "--timing":
		return reviewTiming(p, ref, args[2:])
	case len(args) == 2 && args[1] == "--diff":
		return reviewTranscript(p, ref)
	case len(args) == 5 && args[1] == "--withdraw" && args[3] == "--reason":
		id, observation, err := p.WithdrawHeard(ref, args[2], args[4])
		if err != nil {
			return nil, reviewError(ref, err)
		}
		return struct {
			projectResult
			project.ReviewObservation
		}{projectResult{id, scopedArgs(override, "next")}, observation}, nil
	case len(args) == 8 && args[1] == "--heard" && args[4] == "--sha" && args[6] == "--note":
		start, startErr := strconv.ParseInt(args[2], 10, 64)
		end, endErr := strconv.ParseInt(args[3], 10, 64)
		if startErr != nil || endErr != nil {
			return nil, reviewError(ref, project.ErrHeardRange)
		}
		id, observation, err := p.ReportHeard(ref, args[5], args[7], start, end)
		if err != nil {
			return nil, reviewError(ref, err)
		}
		return struct {
			projectResult
			project.ReviewObservation
			IssueReport *issueReport `json:"issue_report"`
		}{projectResult{id, scopedArgs(override, "next")}, observation,
			newIssueReport(p.RootPath(), observation.Scene, observation.Ref, observation.Digest)}, nil
	case len(args) == 3 && args[1] == "--page":
		var err error
		number, err = strconv.ParseInt(args[2], 10, 64)
		if err != nil || number < 1 {
			return nil, reviewError(ref, project.ErrReviewPage)
		}
	case len(args) != 1:
		return nil, &commandError{Code: "USAGE", Message: "Invalid review arguments.", Hint: "Run cue help review for the available forms."}
	}
	return openReviewPage(p, ref, number, handles)
}

func reviewTranscript(p *project.Project, ref string) (any, *commandError) {
	review, err := p.ReviewTranscript(ref)
	if err != nil {
		return nil, reviewError(ref, err)
	}
	type difference struct {
		project.TranscriptDifference
		ListenArgs []string `json:"listen_args"`
	}
	differences := make([]difference, 0, len(review.Differences))
	for _, item := range review.Differences {
		args := scopedArgs(p.RootPath(), "listen", ref,
			strconv.FormatInt(item.Window.StartMS, 10), strconv.FormatInt(item.Window.EndMS, 10), "--compact")
		differences = append(differences, difference{item, args})
	}
	guidance := "Transcript differences suggest where to listen. Play the compact windows and judge the reading by ear."
	if review.Ref == "" {
		guidance = "There is no transcript alignment for the current script and take. Follow next_args to listen through the take manually."
	}
	return struct {
		projectResult
		Take                string                       `json:"take"`
		AudioSHA256         string                       `json:"audio_sha256"`
		Matches             []project.TranscriptMatch    `json:"matches"`
		Differences         []difference                 `json:"differences"`
		Guidance            string                       `json:"guidance"`
		IssueReport         *issueReport                 `json:"issue_report"`
		PronunciationChecks []project.PronunciationCheck `json:"pronunciation_checks,omitempty"`
	}{projectResult{review.Identity, scopedArgs(p.RootPath(), "review", ref)},
		review.Take, review.AudioSHA256, review.Matches, differences, guidance,
		newIssueReport(p.RootPath(), review.Scene, review.Take, review.AudioSHA256), review.PronunciationChecks}, nil
}

func openReviewPage(p *project.Project, ref string, number int64, handles audioHandles) (any, *commandError) {
	id, page, err := p.ReviewPage(ref, number)
	if err != nil {
		return nil, reviewError(ref, err)
	}
	_, mix, err := p.PrepareReviewAudio(page.Source, page.ReviewSpan)
	if err != nil {
		return nil, reviewError(ref, err)
	}
	rate := page.Source.SampleRate
	result := listenResult{
		Identity: &id, Digest: page.Source.Digest, Stage: page.Source.Stage, Clock: project.ReviewClock(page.Source.Stage),
		SourceSampleRate: rate, StartFrame: page.StartFrame, EndFrame: page.EndFrame,
		DurationMS: media.DurationMS(page.EndFrame-page.StartFrame, rate),
		Label:      fmt.Sprintf("%s %s review page %d", ref, page.Source.Stage, number),
		SampleRate: media.CompactRate, Channels: 1, MixMethod: mix,
		Guidance: listenGuidance, IssueReport: newIssueReport(p.RootPath(), page.Source.Scene, page.Source.Ref, page.Source.Digest),
	}
	if page.Source.Stage == project.DeliveryReviewStage {
		result.IssueReport = newIssueReport(p.RootPath(), "", "", "")
	}
	receipt := playbackReceipt{
		listenResult: result, Source: []byte(p.RootPath()), TakeRef: ref, PreparedReview: true,
		ExpiresAt: handles.now().Add(audioHandleLifetime).UnixMilli(),
	}
	handle := audioHandlePrefix + rand.Text()
	if diagnostic := handles.store(handle, receipt); diagnostic != nil {
		return nil, diagnostic
	}
	guidance := reviewExportGuidance + " " + reviewHeardGuidance
	if page.TimeMap != nil || page.Source.Stage == project.DeliveryReviewStage {
		guidance += " Use absolute milliseconds on the cited audio's timeline for heard reports."
	}
	if number == 1 {
		result.EditorialPolicy = &page.Policy
		guidance += " " + firstReviewGuidance
	}
	if page.EndFrame < page.Source.Frames {
		result.NextArgs = reviewPageArgs(p.RootPath(), ref, number+1)
	}
	result.Guidance = guidance
	return struct {
		listenResult
		Ref                 string                       `json:"ref"`
		Scene               string                       `json:"scene"`
		Page                int64                        `json:"page"`
		CueIDs              []string                     `json:"cue_ids"`
		Transitions         []project.ProgramOverlap     `json:"transitions,omitempty"`
		TimeMap             *media.MixTimeMap            `json:"time_map,omitempty"`
		Handle              string                       `json:"handle"`
		ExpiresAt           int64                        `json:"expires_at"`
		ListenArgs          []string                     `json:"listen_args"`
		PronunciationChecks []project.PronunciationCheck `json:"pronunciation_checks,omitempty"`
	}{
		result, ref, page.Source.Scene, number, page.CueIDs, page.Transitions, page.TimeMap, handle, receipt.ExpiresAt,
		[]string{"listen", handle, "--out", "<path>"}, page.PronunciationChecks,
	}, nil
}

func reviewPageArgs(override, ref string, page int64) []string {
	return scopedArgs(override, "review", ref, "--page", strconv.FormatInt(page, 10))
}

func reviewError(ref string, err error) *commandError {
	diagnostic := &commandError{Subject: ref, Message: err.Error()}
	switch {
	case errors.Is(err, project.ErrReviewPage):
		diagnostic.Code = "INVALID_REVIEW_PAGE"
		diagnostic.Hint = "Start with cue review REF and follow next_args to an available page."
	case errors.Is(err, project.ErrHeardRange):
		diagnostic.Code = "INVALID_HEARD_RANGE"
		diagnostic.Hint = "Use whole milliseconds on the cited audio's timeline with 0 <= START_MS < END_MS and at least one frame."
	case errors.Is(err, project.ErrHeardNote):
		diagnostic.Code = "HEARD_NOTE_REQUIRED"
		diagnostic.Hint = "Supply nonblank UTF-8 evidence of what you heard with --note TEXT."
	case errors.Is(err, project.ErrObservationNotFound):
		diagnostic.Code = "OBSERVATION_NOT_FOUND"
		diagnostic.Hint = "Run cue history REF and use the id of the report you want to withdraw."
	case errors.Is(err, project.ErrWithdrawalReason):
		diagnostic.Code = "WITHDRAWAL_REASON_REQUIRED"
		diagnostic.Hint = "Supply a nonblank UTF-8 explanation with --reason TEXT."
	case errors.Is(err, project.ErrReviewSource):
		if strings.HasPrefix(ref, project.DeliveryPrefix) {
			diagnostic.Code = "STALE_AUDIO_SOURCE"
			diagnostic.Hint = "Use the digest from cue review REF. If the master is damaged, restore it from an intact copy or run cue render program."
			return diagnostic
		}
		diagnostic.Code = "STALE_AUDIO_SOURCE"
		diagnostic.Hint = "Reopen the intended audio with cue review REF and use its digest for --sha. If the retained original is damaged, restore its bytes and run cue check."
	case errors.Is(err, project.ErrReviewCache):
		diagnostic.Code = "REVIEW_CACHE_FAILED"
		diagnostic.Hint = "Check that project metadata storage is writable and retry cue review."
	default:
		diagnostic = projectError(err)
		diagnostic.Subject = ref
	}
	return diagnostic
}
