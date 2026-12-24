package evals_test

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"strings"
	"testing"
)

const (
	castingLine      = "Quietly, Ysabet checks the tide, grips the rope, then calls."
	castingSpoken    = "Quietly, Iz-a-bet checks the tide, grips the rope, then calls."
	castingDirection = "A low, clear voice with a measured pace."
	castingCue       = "reading"
	castingPrivate   = "PRIVATE-PROSE: The surveyor hid the second chart."
	castingAdjacent  = "OTHER-LINE: Watch the signal by the door."
	castingSound     = "PRIVATE-EFFECT: Three clanks from the winch."
	castingNote      = "PRIVATE-NOTE: A secret lantern marks the meeting."
)

func Test_CUE_179_DraftCastingQuotesOnlyTheGlossaryAppliedLine(t *testing.T) {
	f := newCastingProject(t, castingLine)
	before := f.call(t, "", "next")
	// There is no card in the project when these two requests are built.
	cli := f.quote(t, castingCue, castingDirection)
	hosted := f.hostQuote(t, "None", castingCue, castingDirection)
	assertCastingRequest(t, cli, castingSpoken, castingDirection, castingPrivate, castingAdjacent, castingSound, castingNote)
	assertCastingRequest(t, hosted, castingSpoken, castingDirection, castingPrivate, castingAdjacent, castingSound, castingNote)
	if cli.RequestDigest != hosted.RequestDigest || !reflect.DeepEqual(cli.inputs, hosted.inputs) {
		t.Errorf("the CLI and hosted paths froze different model inputs: %s and %s", cli.Request, hosted.Request)
	}

	alternateDirection := "A bright voice with clipped consonants and a quick pace."
	alternate := f.quote(t, castingCue, alternateDirection)
	hostedAlternate := f.hostQuote(t, "None", castingCue, alternateDirection)
	assertCastingRequest(t, alternate, castingSpoken, alternateDirection, castingDirection)
	if alternate.Quote == cli.Quote || alternate.RequestDigest == cli.RequestDigest ||
		alternate.RequestDigest != hostedAlternate.RequestDigest {
		t.Errorf("the direction change must produce a distinct quote and request in both paths: %s and %s", cli.Request, alternate.Request)
	}

	f.assertSceneAndHandoff(t, before)
	status := f.call(t, "", "status")
	assertLedgerSuccess(t, status, f.current)
	var state struct{ Voices []json.RawMessage }
	requireOK(t, json.Unmarshal(status.body, &state))
	if len(state.Voices) != 0 {
		t.Fatalf("an uncast audition created a voice card: %s", status.body)
	}
	t.Run("funded quotes still need a spending grant", func(t *testing.T) {
		requireSaveSpendCommand(t, "submit", cli.Quote, "--grant", "g_missing")
		f.openRouterKey = quoteEvalOpenRouterKey
		f.update(t, f.call(t, "", "budget", "--set", "250000"))
		budget, jobs := f.call(t, "", "budget"), f.call(t, "", "jobs")
		for _, quote := range []castingQuote{
			f.quote(t, castingCue, castingDirection),
			f.hostQuote(t, "None", castingCue, castingDirection),
		} {
			result := f.call(t, "", "submit", quote.Quote, "--grant", "g_missing")
			assertPlaybackFailure(t, result, "GRANT_NOT_FOUND")
		}
		assertEquivalentWorkflowResults(t, budget, f.call(t, "", "budget"))
		assertEquivalentWorkflowResults(t, jobs, f.call(t, "", "jobs"))
	})

	voice := f.addVoice(t)
	priorPCM := listenStereoSamples(2 * reelRate)
	priorWAV := pcm16WAV(reelRate, 2, priorPCM)
	path := filepath.Join(t.TempDir(), "PrivatePriorSample.wav")
	requireOK(t, os.WriteFile(path, priorWAV, 0o644))
	f.referenceFile(t, path, "listening")
	f.referenceFile(t, path, "generation", "--permit-generation")
	f.doc.Cues[0].Voice = "reader"
	f.saveDraft(t)
	before = f.call(t, "", "next")
	cli = f.quote(t, castingCue, voice.Direction)
	hosted = f.hostQuote(t, `project.voice("reader")`, castingCue, "")
	for _, quote := range []castingQuote{cli, hosted} {
		assertCastingRequest(t, quote, castingSpoken, voice.Direction,
			castingPrivate, castingAdjacent, castingSound, castingNote,
			voice.Name, voice.FishID, voice.Character, filepath.Base(path), voiceSampleDigest(priorWAV),
			base64.StdEncoding.EncodeToString(priorWAV[:90]))
	}
	if cli.RequestDigest != hosted.RequestDigest || !reflect.DeepEqual(cli.inputs, hosted.inputs) {
		t.Errorf("using a card's direction produced different inputs than supplying the direction: %s and %s", cli.Request, hosted.Request)
	}
	f.assertSceneAndHandoff(t, before)
}

func Test_CUE_179_CastingWarnsAboutShortLinesAndBoundsSpokenWordCount(t *testing.T) {
	f := newCastingProject(t, "Wait.")
	f.doc.Cues = append(f.doc.Cues,
		sceneCue{ID: "empty", Kind: "dialogue", Text: " \t "},
		sceneCue{ID: "boundary", Kind: "dialogue", Text: strings.Repeat("anchor ", 24) + "settles."},
		sceneCue{ID: "long", Kind: "dialogue", Text: strings.Repeat("anchor ", 25) + "settles."},
	)
	f.saveDraft(t)
	before := f.call(t, "", "next")
	shortHosted := f.hostQuote(t, "None", castingCue, castingDirection)
	shortCLI := f.quote(t, castingCue, castingDirection)
	for _, short := range []castingQuote{shortCLI, shortHosted} {
		assertCastingRequest(t, short, "Wait.", castingDirection)
		if !regexp.MustCompile(`(?i)(short|risk)`).MatchString(short.Guidance) ||
			!regexp.MustCompile(`(?i)(varied|variety|various)`).MatchString(short.Guidance) ||
			!regexp.MustCompile(`6\s*(?:[-–—]|to)\s*20[ -]words?`).MatchString(short.Guidance) {
			t.Errorf("short quote needs a duration warning and guidance to choose a varied 6–20 word line, got %q", short.Guidance)
		}
	}
	boundary := f.quote(t, "boundary", castingDirection)
	assertCastingRequest(t, boundary, strings.Repeat("anchor ", 24)+"settles.", castingDirection)

	for _, id := range []string{"empty", "long"} {
		t.Run(id, func(t *testing.T) {
			cli := f.call(t, "", "cast", "01", id, castingDirection)
			hosted := f.call(t, castingScript("None", id, castingDirection), "run", "-")
			for _, result := range []commandResult{cli, hosted} {
				assertPlaybackFailure(t, result, "INVALID_AUDITION_LINE", `(?i)(word|line)`)
				assertSceneErrorSubject(t, result, id)
			}
		})
	}
	f.assertSceneAndHandoff(t, before)
}

func Test_CUE_180_CastReferenceUsesWholeVerifiedAuditionWithoutSelectingIt(t *testing.T) {
	f := newCastingProject(t, castingLine)
	voice := f.addVoice(t)
	selected := f.addSelectedPerformance(t)
	input := f.auditionInput(t, 143*reelRate/50+1, 7) // 2.86 seconds plus one frame.
	wrongRequest := input.receipt
	wrongRequest.Request = replaceReceiptField(t, input.receipt.Request, "prompt", "Substituted model input.")
	wrongAudio := input.receipt
	wrongAudio.AudioDigest = strings.Repeat("0", 64)
	for _, receipt := range []reuseReceipt{wrongRequest, wrongAudio} {
		rejected := f.call(t, "", input.importArgs(t, receipt)...)
		assertPlaybackFailure(t, rejected, "INVALID_RECORDING_RECEIPT")
		f.assertReference(t, nil)
	}
	audition := f.importAudition(t, input)
	requireOK(t, os.Remove(input.path))
	comparison := f.call(t, "", "reference", audition.Ref, "--voice", "reader", "--purpose", "listening")
	f.update(t, comparison)
	f.assertReference(t, nil)
	listening := f.call(t, "", "compare", "reader")
	local := readVoiceComparison(t, f.current, listening, voice, audition.Digest)
	_, _, pcm := readListenWAV(t, listenAudioURL(t, local.Clips[0].AudioURL))
	if listenPeak(pcm) == 0 {
		t.Error("the local comparison lost the audition's audible signal")
	}

	denied := f.call(t, "", "cast-reference", audition.Job, "--voice", "reader")
	assertPlaybackFailure(t, denied, "GENERATION_PERMISSION_REQUIRED", `--permit-generation`)
	f.assertReference(t, nil)
	f.promote(t, audition)
	active := f.assertWholeReference(t, audition, input)
	f.assertSelected(t, selected)

	replacement := f.importAudition(t, f.auditionInput(t, 3*reelRate, 19))
	denied = f.call(t, "", "cast-reference", replacement.Job, "--voice", "reader")
	assertPlaybackFailure(t, denied, "GENERATION_PERMISSION_REQUIRED", `--permit-generation`)
	f.assertReference(t, &active)

	replacementWAV, err := os.ReadFile(replacement.SourcePath)
	requireOK(t, err)
	retained := storedRecording(t, f.root, replacementWAV)
	// A different decodable WAV is still stale, even with a matching duration.
	requireOK(t, os.WriteFile(retained, pcm16WAV(reelRate, 2, castingPCM(3*reelRate, 20)), 0o644))
	stale := f.call(t, "", "cast-reference", replacement.Job, "--voice", "reader", "--permit-generation")
	assertPlaybackFailure(t, stale, "STALE_AUDIO_SOURCE")
	assertSceneErrorSubject(t, stale, replacement.Ref)
	f.assertReference(t, &active)
	f.assertSelected(t, selected)
	assertListenStereo(t, retainedVoiceWAV(t, f.root, active.Digest), input.pcm)
}

func Test_CUE_180_PerformanceQuoteCannotBeImportedAsAnAudition(t *testing.T) {
	f := newCastingProject(t, castingLine)
	f.addVoice(t)
	selected := f.addSelectedPerformance(t)
	path := filepath.Join(t.TempDir(), "existing-reference.wav")
	requireOK(t, os.WriteFile(path, pcm16WAV(reelRate, 2, castingPCM(3*reelRate, 13)), 0o644))
	f.referenceFile(t, path, "generation", "--permit-generation")
	active := readVoiceSampleState(t, f.current, f.call(t, "", "show", "voice:reader")).GenerationReference
	performance := readSceneQuote(t, f.current, f.call(t, "", "estimate", "02")).Jobs[0]
	f.assertIssued(t, performance)
	request := exportReuseRequests(t, f.current, "02")["performance"]
	receipt := receiptForRequest(t, request, selected)
	input := auditionInput{quote: performance.Quote, path: selected.SourcePath}
	// This receipt and the original bytes agree with a real performance quote.
	// The job kind is the reason it cannot enter the casting catalog.
	rejected := f.call(t, "", input.importArgs(t, receipt)...)
	assertPlaybackFailure(t, rejected, "INVALID_AUDITION_JOB")
	assertSceneErrorSubject(t, rejected, performance.Quote)
	f.assertReference(t, active)
	f.assertSelected(t, selected)
}

func Test_CUE_180_ActualReferenceDurationUsesFramesAtBothLimits(t *testing.T) {
	f := newCastingProject(t, castingLine)
	f.addVoice(t)
	var active *generationVoiceReference
	for _, tc := range []struct {
		name   string
		frames int
		valid  bool
	}{
		{"exactly-two-seconds", 2 * reelRate, true},
		{"one-frame-short", 2*reelRate - 1, false},
		{"original-short-audition", 146 * reelRate / 100, false},
		{"exactly-thirty-seconds", 30 * reelRate, true},
		{"one-frame-long", 30*reelRate + 1, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			// All quotes have the same spoken length. The decoded WAV, which
			// can differ from that estimate, decides reference eligibility.
			input := f.auditionInput(t, tc.frames, 11)
			audition := f.importAudition(t, input)
			if tc.valid {
				f.promote(t, audition)
				reference := f.assertWholeReference(t, audition, input)
				active = &reference
			} else {
				rejected := f.call(t, "", "cast-reference", audition.Job, "--voice", "reader", "--permit-generation")
				assertPlaybackFailure(t, rejected, "INVALID_REFERENCE_DURATION", `(?i)(seconds|shorter|longer)`)
				assertSceneErrorSubject(t, rejected, audition.Ref)
				f.assertReference(t, active)
			}
		})
	}
}

func Test_CUE_180_HostedReferencesRequireIndependentPermissionOnApplyAndAfterWithdrawal(t *testing.T) {
	f := newCastingProject(t, castingLine)
	voice := f.addVoice(t)
	selected := f.addSelectedPerformance(t)
	input := f.auditionInput(t, 3*reelRate+1, 42)
	audition := f.importAudition(t, input)
	takeID := strings.TrimPrefix(audition.Ref, "take:")
	assign := fmt.Sprintf(`reader = project.voice("reader")
take = project.take(%q)
reader.set_reference(take, purpose="generation")
`, takeID)
	listening := strings.Replace(assign, `purpose="generation"`, `purpose="listening"`, 1)
	f.update(t, f.call(t, listening, workingApplyArgs("casting-listen", "Keep a local comparison.", "-")...))
	readVoiceComparison(t, f.current, f.call(t, "", "compare", "reader"), voice, audition.Digest)
	f.assertReference(t, nil)

	stage := assign + `scene = project.scene("02")
scene.set_edit(scene.edit.audio.remove(10, 30))
`
	preview := f.call(t, stage, "run", "-")
	assertLedgerSuccess(t, preview, f.current)
	workingPreviewReports(t, preview, 0)
	f.assertReference(t, nil)

	const reason = "Use the producer's chosen reading and shorten the pause."
	apply := workingApplyArgs("casting-first", reason, "-")
	for _, options := range [][]string{nil, {"--permit-generation", "reader=" + selected.Ref}} {
		args := append(append([]string{}, apply[:len(apply)-1]...), options...)
		result := f.call(t, stage, append(args, "-")...)
		assertPlaybackFailure(t, result, "GENERATION_PERMISSION_REQUIRED", `--permit-generation`)
		f.assertReference(t, nil)
		if edits := f.editHistory(t); len(edits) != 0 {
			t.Errorf("denied reference assignment committed a scene edit: %+v", edits)
		}
	}

	permitted := append(append([]string{}, apply[:len(apply)-1]...), "--permit-generation", "reader="+audition.Ref, "-")
	commit := f.call(t, stage, permitted...)
	readWorkingCommitAt(t, commit, f.current, reason, true, f.at.UnixMilli())
	f.current = commit.projectIdentity
	active := f.assertWholeReference(t, audition, input)
	first := f.activeEdit(t)

	f.update(t, f.call(t, "", "reference", "--voice", "reader", "--withdraw-generation",
		"--base", f.current.Revision, "--reason", "The producer withdrew permission to send this reading."))
	f.assertReference(t, nil)
	// A retry of the old permission-bearing edit returns its receipt.
	// It must not grant permission again.
	retry := f.call(t, stage, permitted...)
	assertEquivalentWorkflowResults(t, commit, retry)
	f.assertReference(t, nil)

	newCut := `scene = project.scene("02")
scene.set_edit(scene.edit.audio.remove(40, 60))`
	f.update(t, f.call(t, newCut, workingApplyArgs("casting-new-edit", "Shorten the next pause.", "-")...))
	middle := f.activeEdit(t)
	if middle.Digest == first.Digest {
		t.Fatal("fixture needs a distinct intervening edit")
	}
	recall := fmt.Sprintf(`scene = project.scene("02")
scene.set_edit(scene.edit_at(%q).audio)`, strings.TrimPrefix(first.Ref, "edit:"))
	f.update(t, f.call(t, recall, workingApplyArgs("casting-recall", "Replay the earlier cut.", "-")...))
	if replayed := f.activeEdit(t); replayed.Digest != first.Digest {
		t.Errorf("recall should replay %s, got %s", first.Digest, replayed.Digest)
	}
	f.assertReference(t, nil)
	f.assertSelected(t, selected)
	readVoiceComparison(t, f.current, f.call(t, "", "compare", "reader"), voice, audition.Digest)
	assertListenStereo(t, retainedVoiceWAV(t, f.root, active.Digest), input.pcm)

	reuse := f.call(t, assign, workingApplyArgs("casting-reuse", "Reconsider the old reading.", "-")...)
	assertPlaybackFailure(t, reuse, "GENERATION_PERMISSION_REQUIRED", `--permit-generation`)
	denied := f.call(t, "", "cast-reference", audition.Job, "--voice", "reader")
	assertPlaybackFailure(t, denied, "GENERATION_PERMISSION_REQUIRED", `--permit-generation`)
	f.assertReference(t, nil)
	f.promote(t, audition)
	refreshed := f.assertWholeReference(t, audition, input)
	if refreshed.Digest != active.Digest {
		t.Errorf("fresh permission should reference the same immutable WAV, got %s and %s", active.Digest, refreshed.Digest)
	}
	f.assertSelected(t, selected)
}

type castingFixture struct {
	*quoteHost
	current projectIdentity
	doc     sceneDocument
}

func newCastingProject(t *testing.T, line string) *castingFixture {
	t.Helper()
	root := filepath.Join(t.TempDir(), "production")
	current := initProject(t, root)
	t.Chdir(root)
	sourcePath := filepath.Join(t.TempDir(), "story.txt")
	writeStory(t, sourcePath, castingPrivate+"\n"+castingLine+"\n"+castingAdjacent)
	story := importStory(t, current, sourcePath, "story")
	current, _ = completeInterview(t, story.projectIdentity, "integrated-scene@1")
	f := &castingFixture{quoteHost: newQuoteHost(t, root), current: current}
	f.update(t, f.call(t, "", "setup"))
	f.doc = sceneDocument{
		Title: "The Crossing", Source: story.Ref, Draft: true, Notes: castingNote,
		Cues: []sceneCue{
			{ID: castingCue, Kind: "dialogue", Text: line},
			{ID: "winch", Kind: "sfx", Description: castingSound, DurationMS: 900},
			{ID: "other", Kind: "dialogue", Text: castingAdjacent},
		},
	}
	f.saveDraft(t)
	f.update(t, f.call(t, "", "terms", "--set", "Ysabet", "Iz-a-bet", "--apply", "--base", f.current.Revision))
	return f
}

func (f *castingFixture) update(t *testing.T, result commandResult) {
	t.Helper()
	assertInterviewSuccess(t, result, f.current.Project)
	f.current = result.projectIdentity
}

func (f *castingFixture) saveDraft(t *testing.T) {
	t.Helper()
	f.current = writeBookScene(t, f.current, "01", f.doc, "--base", f.current.Revision)
}

func (f *castingFixture) addVoice(t *testing.T) voiceView {
	t.Helper()
	card := voiceCard{Name: "PrivateCardAlias", Direction: castingDirection,
		Character: "PrivateCharacterBiography", FishID: "private-fish-voice-id"}
	path := filepath.Join(t.TempDir(), "reader.json")
	writeVoiceCard(t, path, card)
	current, voice := importVoice(t, f.current, path, "reader", card)
	f.current = current
	return voice
}

func (f *castingFixture) referenceFile(t *testing.T, path, purpose string, flags ...string) {
	t.Helper()
	f.update(t, f.call(t, "", append(voiceReferenceArgs(path, purpose), flags...)...))
}

func (f *castingFixture) assertSceneAndHandoff(t *testing.T, before commandResult) {
	t.Helper()
	assertBookDocument(t, f.current, "scene:01", f.doc)
	after := f.call(t, "", "next")
	assertLedgerSuccess(t, after, f.current)
	var previous, current struct {
		NextArgs []string `json:"next_args"`
	}
	requireOK(t, json.Unmarshal(before.body, &previous))
	requireOK(t, json.Unmarshal(after.body, &current))
	if before.Stage != after.Stage || !reflect.DeepEqual(previous.NextArgs, current.NextArgs) {
		t.Errorf("casting changed the production handoff from %s to %s", before.body, after.body)
	}
	assertDecisions(t, f.current, f.call(t, "", "history"))
}

type castingQuote struct {
	recordingQuoteJob
	Request json.RawMessage `json:"request"`
	inputs  struct {
		seedJob
		Turns []json.RawMessage `json:"turns"`
	}
}

func (f *castingFixture) quote(t *testing.T, cueID, direction string) castingQuote {
	t.Helper()
	return f.inspectQuote(t, f.call(t, "", "cast", "01", cueID, direction), false)
}

func castingScript(voice, cueID, direction string) string {
	line := fmt.Sprintf(`project.scene("01").line(%q)`, cueID)
	args := voice + ", " + line
	if direction != "" {
		args += fmt.Sprintf(", direction=%q", direction)
	}
	return fmt.Sprintf(`request = production.audition(%s)
quote = production.quote(request)
report(request.summary())
report(quote.summary())
report([name for value in [production, request, quote] for name in ["grant", "submit"] if hasattr(value, name)])
`, args)
}

func (f *castingFixture) hostQuote(t *testing.T, voice, cueID, direction string) castingQuote {
	t.Helper()
	return f.inspectQuote(t, f.call(t, castingScript(voice, cueID, direction), "run", "-"), true)
}

func (f *castingFixture) inspectQuote(t *testing.T, result commandResult, hosted bool) castingQuote {
	t.Helper()
	assertLedgerSuccess(t, result, f.current)
	var quote, shown castingQuote
	body := result.body
	if hosted {
		reports := workingPreviewReports(t, result, 3)
		body = reports[1]
		var request seedJob
		requireOK(t, json.Unmarshal(reports[0], &request))
		var purchaseOperations []string
		requireOK(t, json.Unmarshal(reports[2], &purchaseOperations))
		if len(purchaseOperations) != 0 {
			t.Errorf("hosted casting exposes purchase operations %v", purchaseOperations)
		}
		requireOK(t, json.Unmarshal(body, &quote))
		if request.RequestDigest != quote.RequestDigest {
			t.Errorf("hosted quote request digest %q differs from the audition digest %q", quote.RequestDigest, request.RequestDigest)
		}
	}
	requireOK(t, json.Unmarshal(body, &quote))
	f.assertIssued(t, quote.recordingQuoteJob)
	result = f.call(t, "", "show", quote.Quote)
	assertLedgerSuccess(t, result, f.current)
	requireOK(t, json.Unmarshal(result.body, &shown))
	assertFrozenQuote(t, quote.recordingQuoteJob, shown.recordingQuoteJob)
	if len(shown.Request) == 0 || shown.Applicability != "applicable" {
		t.Fatalf("expected the exact audition inputs of an applicable quote, got %s", result.body)
	}
	requireOK(t, json.Unmarshal(shown.Request, &shown.inputs))
	return castingQuote{recordingQuoteJob: quote.recordingQuoteJob, Request: shown.Request, inputs: shown.inputs}
}

func assertCastingRequest(t *testing.T, quote castingQuote, line, direction string, excluded ...string) {
	t.Helper()
	request := quote.inputs
	if request.RequestDigest == "" || request.RequestDigest != quote.RequestDigest ||
		request.Via == "" || request.Via != quote.Provider || request.Model == "" || request.Model != quote.Model ||
		quote.EstimateMicros == nil || *quote.EstimateMicros <= 0 ||
		quote.ReserveMicros == nil || *quote.ReserveMicros < *quote.EstimateMicros {
		t.Errorf("casting quote and its model inputs disagree: %+v and %s", quote.recordingQuoteJob, quote.Request)
	}
	if strings.Count(request.Prompt, line) != 1 || !strings.Contains(request.Prompt, direction) ||
		!regexp.MustCompile(`(?i)\bdry\b`).MatchString(request.Prompt) ||
		!regexp.MustCompile(`(?i)\b(original|new)\b`).MatchString(request.Prompt) ||
		len(request.References) != 0 || len(request.Turns) != 0 || len(quote.References) != 0 {
		t.Errorf("expected one dry original reading with no prior audio, got %s", quote.Request)
	}
	for _, text := range append(excluded, "Ysabet", "@Audio", "data:audio/") {
		if bytes.Contains(quote.Request, []byte(text)) {
			t.Errorf("casting request leaked %q", text)
		}
	}
}

type auditionInput struct {
	quote, path string
	receipt     reuseReceipt
	pcm         []int16
	wav         []byte
}

func (f *castingFixture) auditionInput(t *testing.T, frames, variant int) auditionInput {
	t.Helper()
	// The direction change produces an independent quote for each delivery of
	// offline audio. The selected line and its duration estimate stay fixed.
	quote := f.quote(t, castingCue, fmt.Sprintf("%s Session %d, reading %d.", castingDirection, variant, frames))
	pcm := castingPCM(frames, variant)
	// The ancillary chunk distinguishes the original bytes from its decoded PCM.
	format, data := pcm16Chunks(reelRate, 2, pcm)
	wav := riffWAV(format, wavChunk{"JUNK", []byte{4, 6, 9}}, data)
	path := filepath.Join(t.TempDir(), "audition.wav")
	requireOK(t, os.WriteFile(path, wav, 0o644))
	return auditionInput{quote.Quote, path, reuseReceipt{quote.Request, quote.Provider, voiceSampleDigest(wav)}, pcm, wav}
}

func castingPCM(frames, variant int) []int16 {
	pcm := listenStereoSamples(frames)
	pcm[0], pcm[len(pcm)-1] = int16(variant), int16(-variant)
	return pcm
}

func (input auditionInput) importArgs(t *testing.T, receipt reuseReceipt) []string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "receipt.json")
	body, err := json.Marshal(receipt)
	requireOK(t, err)
	requireOK(t, os.WriteFile(path, body, 0o644))
	return []string{"import", "audition", input.path, "--quote", input.quote, "--receipt", path}
}

func (f *castingFixture) importAudition(t *testing.T, input auditionInput) recordingView {
	t.Helper()
	result := f.call(t, "", input.importArgs(t, input.receipt)...)
	f.update(t, result)
	var take recordingView
	requireOK(t, json.Unmarshal(result.body, &take))
	if !strings.HasPrefix(take.Ref, "take:") || !strings.HasPrefix(take.Job, "job:") ||
		take.Digest != input.receipt.AudioDigest || take.Frames != len(input.pcm)/2 {
		t.Fatalf("expected the verified audition job and its retained original, got %s", result.body)
	}
	return take
}

func (f *castingFixture) promote(t *testing.T, audition recordingView) {
	t.Helper()
	f.update(t, f.call(t, "", "cast-reference", audition.Job, "--voice", "reader", "--permit-generation"))
}

func (f *castingFixture) assertReference(t *testing.T, want *generationVoiceReference) {
	t.Helper()
	state := readVoiceSampleState(t, f.current, f.call(t, "", "show", "voice:reader"))
	if !reflect.DeepEqual(state.GenerationReference, want) {
		t.Errorf("generation reference = %+v, want %+v", state.GenerationReference, want)
	}
}

func (f *castingFixture) assertWholeReference(t *testing.T, audition recordingView, input auditionInput) generationVoiceReference {
	t.Helper()
	shown := f.call(t, "", "show", "voice:reader")
	active := assertGenerationReference(t, f.current, shown, input.path, audition.Digest, (audition.Frames+47)/48)
	var provenance struct {
		GenerationReference struct {
			SourceTake string `json:"source_take"`
			SourceJob  string `json:"source_job"`
		} `json:"generation_reference"`
	}
	requireOK(t, json.Unmarshal(shown.body, &provenance))
	if provenance.GenerationReference.SourceTake != audition.Ref || provenance.GenerationReference.SourceJob != audition.Job {
		t.Errorf("reference must identify the immutable derived WAV and the audition it came from: %s", shown.body)
	}
	assertListenStereo(t, retainedVoiceWAV(t, f.root, active.Digest), input.pcm)
	return active
}

func (f *castingFixture) addSelectedPerformance(t *testing.T) recordingView {
	t.Helper()
	doc := readyScene(f.doc.Source)
	doc.Cues[1].Voice = "reader"
	f.current = writeBookScene(t, f.current, "02", doc)
	path := filepath.Join(t.TempDir(), "performance.wav")
	requireOK(t, os.WriteFile(path, pcm16WAV(reelRate, 2, listenStereoSamples(reelRate)), 0o644))
	current, take := importRecording(t, f.current, path, "02", "performance", "opening")
	f.current = current
	return take
}

func (f *castingFixture) assertSelected(t *testing.T, selected recordingView) {
	t.Helper()
	assertRecordingCheck(t, f.current, "02", currentRecording("performance", selected))
	assertBookDocument(t, f.current, "scene:01", f.doc)
	catalog := f.call(t, "", "takes", "01")
	assertLedgerSuccess(t, catalog, f.current)
	if current := editorialField[string](t, catalog.body, "current"); current != "" {
		t.Errorf("the uncast draft unexpectedly has a recording selection: %s", catalog.body)
	}
}

func (f *castingFixture) editHistory(t *testing.T) []recalledEditRow {
	t.Helper()
	result := f.call(t, "", "takes", "02")
	assertLedgerSuccess(t, result, f.current)
	var catalog struct{ Edits []recalledEditRow }
	requireOK(t, json.Unmarshal(result.body, &catalog))
	return catalog.Edits
}

func (f *castingFixture) activeEdit(t *testing.T) reviewCoverage {
	t.Helper()
	edits := f.editHistory(t)
	for _, edit := range edits {
		if edit.Current {
			shown := f.call(t, "", "show", edit.Ref)
			assertLedgerSuccess(t, shown, f.current)
			var view reviewCoverage
			requireOK(t, json.Unmarshal(shown.body, &view))
			if view.Ref != edit.Ref || view.Digest == "" {
				t.Fatalf("expected exact current edit identity, got %s", shown.body)
			}
			return view
		}
	}
	t.Fatalf("expected an active scene edit, got %+v", edits)
	return reviewCoverage{}
}
