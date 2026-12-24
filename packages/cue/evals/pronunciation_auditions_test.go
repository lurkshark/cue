package evals_test

import (
	"encoding/base64"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
)

func Test_CUE_181_LineTestQuotesTheSelectedVoiceAndExactPermittedReference(t *testing.T) {
	f := newPronunciationFixture(t, "pilot")
	const canonical = "By dawn, Ysabet will see the lantern."
	const spoken = "By dawn, Ee sah bet will see the lantern."
	doc := dialogueScene(f.source,
		spokenCue("signal", "dispatcher", canonical),
		spokenCue("neighbor", "pilot", "Leave the sealed chart by the window."))
	f.writeScene(t, "01", doc)
	f.setReading(t, "Ysabet", "Ee sah bet")
	selected := f.attach(t, "dispatcher", "generation", 3400)
	f.attach(t, "dispatcher", "listening", 6200)
	f.attach(t, "pilot", "generation", 9100)

	var performance seedJob
	requireOK(t, json.Unmarshal(exportReuseRequests(t, f.current, "01")["performance"], &performance))
	if len(performance.References) != 2 {
		t.Fatalf("fixture needs both speakers' generation references, got %d", len(performance.References))
	}
	want := performance.References[0]
	if want.Voice != "dispatcher" || want.Digest != selected.Digest || want.Data == "" {
		t.Fatalf("fixture must export the dispatcher reference from the compiled scene, got %s %s", want.Voice, want.Digest)
	}

	quote := f.testLine(t, "01", "signal")
	if quote.Canonical != canonical || quote.Spoken != spoken {
		t.Errorf("line test text = %q / %q, want %q / %q", quote.Canonical, quote.Spoken, canonical, spoken)
	}
	assertLineTestRequest(t, quote, want, spoken, doc.Cues[1].Text, firstSourceText)
	assertBookDocument(t, f.current, "scene:01", doc)

	f.attach(t, "dispatcher", "listening", 10400)
	unchanged := readQuoteInspection(t, f.current, f.call(t, "", "show", quote.Quote))
	if unchanged.Applicability != "applicable" || unchanged.RequestDigest != quote.RequestDigest {
		t.Errorf("listening sample changed quote applicability or request identity: %+v", unchanged)
	}

	f.update(t, f.call(t, "", "reference", "--voice", "dispatcher", "--withdraw-generation",
		"--base", f.current.Revision, "--reason", "The actor withdrew generation permission."))
	stale := readQuoteInspection(t, f.current, f.call(t, "", "show", quote.Quote))
	if stale.Applicability != "stale" || !slices.Contains(stale.NextArgs, "test-line") {
		t.Errorf("a withdrawn reference needs a stale quote with a line-test refresh action: %+v", stale)
	}
	result := f.call(t, "", "test-line", "01", "signal")
	assertPlaybackFailure(t, result, "GENERATION_REFERENCE_REQUIRED", "(?i)reference")
	assertSceneErrorSubject(t, result, "dispatcher")
	assertBookDocument(t, f.current, "scene:01", doc)
}

func Test_CUE_181_TermExcerptIsContiguousAndOccurrenceMustBeUnambiguous(t *testing.T) {
	f := newPronunciationFixture(t)
	const term = "sough"
	const reading = "soo"
	const long = "Before we lower the shutter and count each lamp along the road we can hear the soft sough of the pines where the steep river bends beside the abandoned mill and the water runs under the weathered wooden bridge."
	const repeated = "Listen for the soft sough of the pines, then the sharp sough of the reeds."
	doc := dialogueScene(f.source, spokenCue("long", "dispatcher", long),
		spokenCue("repeated", "dispatcher", repeated), spokenCue("near", "dispatcher", "The dough is still rising on the sill."))
	f.writeScene(t, "01", doc)
	f.setReading(t, term, reading)
	f.attach(t, "dispatcher", "generation", 3400)

	t.Run("overlong line with one occurrence", func(t *testing.T) {
		quote := f.testLine(t, "scene:01", "long", "--term", term)
		words := strings.Fields(quote.Excerpt)
		if quote.Canonical != long || !strings.Contains(" "+long+" ", " "+quote.Excerpt+" ") ||
			len(words) < 2 || !slices.Contains(words, term) || len(strings.Fields(quote.Spoken)) > 25 ||
			strings.Replace(quote.Excerpt, term, reading, 1) != quote.Spoken {
			t.Errorf("expected a bounded contiguous excerpt with the canonical occurrence, got text %q, excerpt %q, spoken %q",
				quote.Canonical, quote.Excerpt, quote.Spoken)
		}
		if strings.Count(quote.inputs.Prompt, quote.Spoken) != 1 || strings.Contains(quote.inputs.Prompt, long) {
			t.Errorf("frozen request must read only the quoted variant once, got %q", quote.inputs.Prompt)
		}
		assertLineTestPrice(t, quote)
	})
	t.Run("overlong full line", func(t *testing.T) {
		result := f.call(t, "", "test-line", "01", "long")
		assertPlaybackFailure(t, result, "INVALID_AUDITION_LINE", "--term")
		assertSceneErrorSubject(t, result, "long")
	})
	t.Run("missing whole phrase", func(t *testing.T) {
		result := f.call(t, "", "test-line", "01", "near", "--term", "ough")
		assertPlaybackFailure(t, result, "TEST_TERM_NOT_FOUND", "terms.*--find")
		assertSceneErrorSubject(t, result, "near")
	})
	t.Run("repeated term and unique alternative", func(t *testing.T) {
		result := f.call(t, "", "test-line", "01", "repeated", "--term", term)
		assertPlaybackFailure(t, result, "AMBIGUOUS_TEST_TERM", "(?i)(phrase|context)")
		assertSceneErrorSubject(t, result, "repeated")
		quote := f.testLine(t, "01", "repeated", "--term", "sharp sough")
		if !strings.Contains(quote.Excerpt, "sharp sough") || !strings.Contains(quote.Spoken, "sharp soo") {
			t.Errorf("the unique longer phrase must resolve the selected occurrence: excerpt %q, spoken %q", quote.Excerpt, quote.Spoken)
		}
	})
	assertBookDocument(t, f.current, "scene:01", doc)
}

func Test_CUE_182_EstimateAndReviewLeadWithExistingPronunciationEvidence(t *testing.T) {
	f := newPronunciationFixture(t, "pilot", "reader")
	const term = "sough"
	const pilotLine = "I can hear the sough beyond the wall."
	const answer = "The sough sounds closer when the tide turns."
	const repeat = "Wait for the sough before opening the gate."
	f.writeScene(t, "01", dialogueScene(f.source,
		spokenCue("first", "dispatcher", "The sough of the pines carried over the wall."),
		spokenCue("answer", "reader", answer),
		spokenCue("repeat", "reader", repeat),
		spokenCue("other", "reader", "Leave the lamp to burn until morning.")))
	f.writeScene(t, "echo", dialogueScene(f.source, spokenCue("heard", "pilot", pilotLine)))
	f.setReading(t, term, "soo")
	for i, voice := range []string{"dispatcher", "pilot", "reader"} {
		f.attach(t, voice, "generation", int16(2400+i*1000))
	}
	// An audition in the same voice without this term cannot cover the reader.
	f.importAudition(t, f.castLine(t, "other", "reader"), 2110)
	first := f.importAudition(t, f.castLine(t, "first", "dispatcher"), 2860)

	request := exportReuseRequests(t, f.current, "echo")["performance"]
	current, matched, _ := transcriptTake(t, f.current, "echo", "heard", 3000, 2900)
	f.current = requireReuseReceipt(t, current, matched, receiptForRequest(t, request, matched))
	f.current = importTranscript(t, f.current, matched, transcriptSegment{400, 2100, "I can hear the sow beyond the wall."})

	estimateResult := f.call(t, "", "estimate", "01")
	estimate := readSceneQuote(t, f.current, estimateResult)
	performance := indexQuoteJobs(t, estimate, "performance")["performance"]
	f.assertIssued(t, performance)
	// The main scene has 32 spoken words and four turns.
	assertQuotePrice(t, performance, "performance", strategySeedModel, "openrouter",
		"duration", 20_000, 50_000, 75_000)
	assertNewQuoteSpend(t, estimate, 50_000, 75_000)

	want := map[string]pronunciationEvidence{
		"dispatcher": {Kind: "audition", Take: first.Ref},
		"pilot":      {Kind: "matched_take", Take: matched.Ref},
	}
	var check pronunciationCheck
	t.Run("estimate", func(t *testing.T) {
		check = readPronunciationCheck(t, f.current, estimateResult, term)
		assertPronunciationSuggestion(t, check, want)
	})
	t.Run("recording review", func(t *testing.T) {
		review := readPronunciationCheck(t, f.current, f.call(t, "", "review", matched.Ref), term)
		assertPronunciationSuggestion(t, review, want)
	})
	if t.Failed() {
		return
	}

	for _, evidence := range check.Evidence {
		wantTake := first
		if evidence.Kind == "matched_take" {
			wantTake = matched
		}
		f.assertEvidencePlayback(t, term, evidence, wantTake)
	}
	test := f.inspectLineTest(t, f.call(t, "", check.SuggestedTests[0].Args...))
	excerpt := test.Excerpt
	if excerpt == "" {
		excerpt = test.Canonical
	}
	if !slices.Contains([]string{answer, repeat}, test.Canonical) || !strings.Contains(test.Canonical, excerpt) ||
		!slices.Contains(strings.Fields(excerpt), term) || test.Spoken != strings.Replace(excerpt, term, "soo", 1) ||
		len(test.inputs.References) != 1 || test.inputs.References[0].Voice != "reader" {
		t.Errorf("suggested command should quote the uncovered reader's term in context; got %q", test.Spoken)
	}
	take := f.importAudition(t, test.castingQuote, 3120)
	want["reader"] = pronunciationEvidence{Kind: "test", Take: take.Ref}
	updated := f.call(t, "", "estimate", "01")
	estimate = readSceneQuote(t, f.current, updated)
	after := indexQuoteJobs(t, estimate, "performance")["performance"]
	if after.RequestDigest != performance.RequestDigest {
		t.Errorf("retaining a pronunciation test changed the main performance request")
	}
	assertNewQuoteSpend(t, estimate, 50_000, 75_000)
	for _, result := range []commandResult{updated, f.call(t, "", "review", matched.Ref)} {
		check = readPronunciationCheck(t, f.current, result, term)
		assertPronunciationEvidence(t, check, want, nil)
		if len(check.SuggestedTests) != 0 {
			t.Errorf("evidence already covers every speaker, got additional test suggestions %+v", check.SuggestedTests)
		}
	}
	if i := slices.IndexFunc(check.Evidence, func(e pronunciationEvidence) bool {
		return e.Voice == "reader" && e.Kind == "test" && e.Take == take.Ref
	}); i >= 0 {
		f.assertEvidencePlayback(t, term, check.Evidence[i], take)
	}
}

func Test_CUE_183_SupersedingASpeakerVariantPreservesEvidenceAndScope(t *testing.T) {
	f := newPronunciationFixture(t, "pilot")
	const term = "sough"
	const first = "I heard the sough at the quay."
	const other = "The sough went on after dark."
	const unrelated = "Leave the lantern by the door."
	opening := dialogueScene(f.source,
		spokenCue("watch", "dispatcher", first),
		spokenCue("reply", "pilot", other),
		spokenCue("other", "dispatcher", unrelated))
	echo := dialogueScene(f.source, spokenCue("watch", "dispatcher", other))
	f.writeScene(t, "01", opening)
	f.writeScene(t, "echo", echo)
	f.setReading(t, term, "soo")

	current, primary, _ := transcriptTake(t, f.current, "01", "night-watch", 3600, 4200)
	current, later, _ := transcriptTake(t, current, "echo", "late-watch", 2400, 5600)
	f.current = importTranscript(t, current, primary,
		transcriptSegment{300, 1000, first}, transcriptSegment{1200, 2100, other},
		transcriptSegment{2400, 3100, unrelated})
	f.current = importTranscript(t, f.current, later, transcriptSegment{300, 1500, other})
	beforeIssues := f.call(t, "", "issues")
	assertLedgerSuccess(t, beforeIssues, f.current)
	beforeReel := readTermReel(t, f.current, f.call(t, "", "compare", "--term", term))
	if len(beforeReel.Index) != 3 || beforeReel.AudioURL == "" {
		t.Fatal("fixture needs playable ranges for all three canonical occurrences")
	}

	affected := []glossaryLine{{"scene:01", "watch", "dispatcher"}, {"scene:echo", "watch", "dispatcher"}}
	unreviewed := []glossaryLine{{"scene:01", "reply", "pilot"}}
	original := f.note(t, term, "dispatcher", "sow", "Keep the dockworker's regional vowel.", primary.Ref, "", affected)
	f.assertVariants(t, term, original, nil, unreviewed)

	for _, invalid := range []struct{ voice, reason, evidence string }{
		{"dispatcher", " ", later.Ref},
		{"dispatcher", "Change the reading after listening.", "take:missing"},
		{"pilot", "This is a different speaker.", primary.Ref},
	} {
		rejected := f.call(t, "", "terms", "--note", term, "--voice", invalid.voice, "--reading", "soo",
			"--reason", invalid.reason, "--evidence", invalid.evidence, "--supersedes", original.ID)
		assertSceneRejection(t, rejected, "")
	}
	f.assertVariants(t, term, original, nil, unreviewed)

	successor := f.note(t, term, "dispatcher", "soo", "Use the crew's later reading for continuity.", later.Ref, original.ID, affected)
	if successor.ID == original.ID {
		t.Error("superseding a pronunciation note must preserve the earlier identity")
	}
	f.assertVariants(t, term, successor, []pronunciationNote{original}, unreviewed)

	afterReel := readTermReel(t, f.current, f.call(t, "", "compare", "--term", term))
	if !reflect.DeepEqual(beforeReel.Matches, afterReel.Matches) ||
		!reflect.DeepEqual(beforeReel.Index, afterReel.Index) || beforeReel.AudioURL != afterReel.AudioURL {
		t.Error("recording a pronunciation choice changed the canonical occurrences or their audio")
	}
	var previous, observed struct{ Issues []json.RawMessage }
	requireOK(t, json.Unmarshal(beforeIssues.body, &previous))
	result := f.call(t, "", "issues")
	assertLedgerSuccess(t, result, f.current)
	requireOK(t, json.Unmarshal(result.body, &observed))
	if !reflect.DeepEqual(previous.Issues, observed.Issues) {
		t.Errorf("superseding the exception created or changed defects: %s", result.body)
	}
	assertBookDocument(t, f.current, "scene:01", opening)
	assertBookDocument(t, f.current, "scene:echo", echo)
	for _, scene := range []string{"01", "echo"} {
		assertGlossaryReadings(t, f.current, f.call(t, "", "context", scene), glossaryReading{term, "soo"})
	}
}

type pronunciationFixture struct {
	*quoteHost
	current projectIdentity
	source  string
}

func newPronunciationFixture(t *testing.T, voices ...string) *pronunciationFixture {
	t.Helper()
	root, current, source := sceneBookProject(t, "integrated-scene@1")
	for _, voice := range voices {
		path := filepath.Join(t.TempDir(), voice+".json")
		card := voiceCard{Name: voice, Direction: "With a light, clear voice."}
		writeVoiceCard(t, path, card)
		current, _ = importVoice(t, current, path, voice, card)
	}
	return &pronunciationFixture{newQuoteHost(t, root), current, source}
}

func (f *pronunciationFixture) update(t *testing.T, result commandResult) {
	t.Helper()
	assertInterviewSuccess(t, result, f.current.Project)
	f.current = result.projectIdentity
}

func (f *pronunciationFixture) writeScene(t *testing.T, id string, doc sceneDocument) {
	t.Helper()
	f.current = writeBookScene(t, f.current, id, doc)
}

func (f *pronunciationFixture) setReading(t *testing.T, term, reading string) {
	t.Helper()
	f.update(t, f.call(t, "", "terms", "--set", term, reading, "--apply", "--base", f.current.Revision))
}

func (f *pronunciationFixture) attach(t *testing.T, voice, purpose string, amplitude int16) *generationVoiceReference {
	t.Helper()
	path := filepath.Join(t.TempDir(), purpose+".wav")
	writeSeedWAV(t, path, amplitude)
	args := []string{"reference", path, "--voice", voice, "--purpose", purpose}
	if purpose == "generation" {
		args = append(args, "--permit-generation")
	}
	f.update(t, f.call(t, "", args...))
	state := readVoiceSampleState(t, f.current, f.call(t, "", "show", "voice:"+voice))
	if state.GenerationReference == nil || state.GenerationReference.Digest == "" {
		t.Fatal("fixture must retain the voice's generation reference")
	}
	return state.GenerationReference
}

type lineTestQuote struct {
	castingQuote
	Canonical string `json:"canonical_text"`
	Excerpt   string `json:"excerpt"`
	Spoken    string `json:"spoken_text"`
	Optional  bool   `json:"optional"`
}

func (f *pronunciationFixture) testLine(t *testing.T, scene, cue string, flags ...string) lineTestQuote {
	t.Helper()
	return f.inspectLineTest(t, f.call(t, "", append([]string{"test-line", scene, cue}, flags...)...))
}

func (f *pronunciationFixture) inspectLineTest(t *testing.T, result commandResult) lineTestQuote {
	t.Helper()
	var quote lineTestQuote
	requireOK(t, json.Unmarshal(result.body, &quote))
	quote.castingQuote = (&castingFixture{quoteHost: f.quoteHost, current: f.current}).inspectQuote(t, result, false)
	if !quote.Optional {
		t.Errorf("line-test estimate must identify its cost as optional: %s", result.body)
	}
	return quote
}

func assertLineTestRequest(t *testing.T, quote lineTestQuote, want seedReference, spoken string, excluded ...string) {
	t.Helper()
	assertSeedReferences(t, quote.References, want)
	if len(quote.inputs.References) == 1 {
		ref := quote.inputs.References[0]
		wav, err := base64.StdEncoding.DecodeString(ref.Data)
		requireOK(t, err)
		if ref.seedReferenceIdentity != want.seedReferenceIdentity || ref.Data != want.Data || voiceSampleDigest(wav) != want.Digest {
			t.Error("frozen line-test attachment differs from the exact permitted WAV")
		}
	} else {
		t.Errorf("expected one frozen reference, got %d", len(quote.inputs.References))
	}
	if strings.Count(quote.inputs.Prompt, spoken) != 1 {
		t.Errorf("expected exactly one reading of %q in the frozen prompt, got %q", spoken, quote.inputs.Prompt)
	}
	for _, value := range excluded {
		if strings.Contains(quote.inputs.Prompt, strings.TrimSpace(value)) {
			t.Errorf("the single-line request includes extra text %q", value)
		}
	}
	assertLineTestPrice(t, quote)
}

func assertLineTestPrice(t *testing.T, quote lineTestQuote) {
	t.Helper()
	// These fixtures use only whitespace-separated spoken words so the Seed
	// time and price can be checked without sharing the production tokenizer.
	duration := int64(len(strings.Fields(quote.Spoken)))*500 + 1000
	if quote.Basis != "duration" || quote.DurationMS != duration ||
		quote.EstimateMicros == nil || *quote.EstimateMicros != duration*5/2 {
		t.Errorf("line-test price must come from its own %d ms of spoken text, got %+v", duration, quote.recordingQuoteJob)
	}
}

func (f *pronunciationFixture) castLine(t *testing.T, cue, voice string) castingQuote {
	t.Helper()
	script := castingScript(`project.voice("`+voice+`")`, cue, "")
	return (&castingFixture{quoteHost: f.quoteHost, current: f.current}).inspectQuote(t, f.call(t, script, "run", "-"), true)
}

func (f *pronunciationFixture) importAudition(t *testing.T, quote castingQuote, amplitude int16) recordingView {
	t.Helper()
	path := filepath.Join(t.TempDir(), "offline-audition.wav")
	wav := pcm16WAV(reelRate, 2, castingPCM(3*reelRate, int(amplitude)))
	requireOK(t, os.WriteFile(path, wav, 0o644))
	input := auditionInput{
		quote: quote.Quote, path: path,
		receipt: reuseReceipt{quote.Request, quote.Provider, voiceSampleDigest(wav)},
	}
	result := f.call(t, "", input.importArgs(t, input.receipt)...)
	f.update(t, result)
	requireOK(t, os.Remove(path))
	var take recordingView
	requireOK(t, json.Unmarshal(result.body, &take))
	if !strings.HasPrefix(take.Ref, "take:") || take.Digest != input.receipt.AudioDigest {
		t.Fatalf("expected retained offline audio, got %s", result.body)
	}
	return take
}

type pronunciationEvidence struct {
	Voice       string   `json:"voice"`
	Kind        string   `json:"kind"`
	Take        string   `json:"take"`
	CompareArgs []string `json:"compare_args"`
}

type pronunciationCheck struct {
	Term            string                  `json:"term"`
	Evidence        []pronunciationEvidence `json:"evidence"`
	UncoveredVoices []string                `json:"uncovered_voices"`
	SuggestedTests  []struct {
		Voice string   `json:"voice"`
		Args  []string `json:"test_args"`
	} `json:"suggested_tests"`
}

func readPronunciationCheck(t *testing.T, current projectIdentity, result commandResult, term string) pronunciationCheck {
	t.Helper()
	assertLedgerSuccess(t, result, current)
	var response struct {
		Checks []pronunciationCheck `json:"pronunciation_checks"`
	}
	requireOK(t, json.Unmarshal(result.body, &response))
	var matches []pronunciationCheck
	for _, check := range response.Checks {
		if check.Term == term {
			matches = append(matches, check)
		}
	}
	if len(matches) != 1 {
		t.Fatalf("expected one cross-voice pronunciation check for %q, got %+v", term, response.Checks)
	}
	return matches[0]
}

func assertPronunciationSuggestion(t *testing.T, check pronunciationCheck, want map[string]pronunciationEvidence) {
	t.Helper()
	assertPronunciationEvidence(t, check, want, []string{"reader"})
	if len(check.SuggestedTests) != 1 || check.SuggestedTests[0].Voice != "reader" ||
		!slices.Contains(check.SuggestedTests[0].Args, "test-line") {
		t.Fatalf("two occurrences by the uncovered reader should yield one runnable optional test, got %+v", check.SuggestedTests)
	}
}

func assertPronunciationEvidence(t *testing.T, check pronunciationCheck, want map[string]pronunciationEvidence, uncovered []string) {
	t.Helper()
	if !slices.Equal(check.UncoveredVoices, uncovered) {
		t.Errorf("uncovered speakers = %v, want %v", check.UncoveredVoices, uncovered)
	}
	for voice, expected := range want {
		if !slices.ContainsFunc(check.Evidence, func(e pronunciationEvidence) bool {
			return e.Voice == voice && e.Kind == expected.Kind && e.Take == expected.Take && len(e.CompareArgs) > 0
		}) {
			t.Errorf("no %s comparison for %s using %s: %+v", expected.Kind, voice, expected.Take, check.Evidence)
		}
	}
	for _, e := range check.Evidence {
		if slices.Contains(uncovered, e.Voice) {
			t.Errorf("uncovered speaker %s was credited with unrelated evidence %s", e.Voice, e.Take)
		}
	}
}

func (f *pronunciationFixture) assertEvidencePlayback(t *testing.T, term string, evidence pronunciationEvidence, take recordingView) {
	t.Helper()
	if len(evidence.CompareArgs) == 0 || evidence.Take != take.Ref {
		t.Fatalf("expected a runnable comparison for %s, got %+v", take.Ref, evidence)
	}
	result := f.call(t, "", evidence.CompareArgs...)
	assertLedgerSuccess(t, result, f.current)
	var playback struct {
		batchReelView
		Digest string `json:"digest"`
	}
	requireOK(t, json.Unmarshal(result.body, &playback))
	if evidence.Kind == "matched_take" && !slices.Contains(evidence.CompareArgs, term) {
		t.Errorf("matched performance link should compare the term in context, got %v", evidence.CompareArgs)
	}
	if playback.AudioURL == "" || (playback.Digest != take.Digest && !slices.ContainsFunc(playback.Index, func(row batchIndexEntry) bool {
		return row.SourceDigest == take.Digest && row.SourceEndFrame > row.SourceStartFrame
	})) {
		t.Errorf("comparison %v did not play an excerpt of %s", evidence.CompareArgs, take.Ref)
	}
}

type pronunciationNote struct {
	ID         string `json:"id"`
	Term       string `json:"term"`
	Voice      string `json:"voice"`
	Reading    string `json:"reading"`
	Reason     string `json:"reason"`
	Evidence   string `json:"evidence"`
	Supersedes string `json:"supersedes"`
}

func (f *pronunciationFixture) note(t *testing.T, term, voice, reading, reason, evidence, supersedes string, affected []glossaryLine) pronunciationNote {
	t.Helper()
	args := []string{"terms", "--note", term, "--voice", voice, "--reading", reading, "--reason", reason, "--evidence", evidence}
	if supersedes != "" {
		args = append(args, "--supersedes", supersedes)
	}
	result := f.call(t, "", args...)
	f.update(t, result)
	var response struct {
		Note     pronunciationNote `json:"note"`
		Affected []glossaryLine    `json:"affected_cues"`
	}
	requireOK(t, json.Unmarshal(result.body, &response))
	want := pronunciationNote{response.Note.ID, term, voice, reading, reason, evidence, supersedes}
	if response.Note.ID == "" || response.Note != want || !slices.Equal(response.Affected, affected) {
		t.Fatalf("expected the stored note %+v and only affected cues %+v, got %s", want, affected, result.body)
	}
	return response.Note
}

func (f *pronunciationFixture) assertVariants(t *testing.T, term string, current pronunciationNote, prior []pronunciationNote, unreviewed []glossaryLine) {
	t.Helper()
	for _, args := range [][]string{{"terms", "--find", term}, {"compare", "--term", term}} {
		result := f.call(t, "", args...)
		assertLedgerSuccess(t, result, f.current)
		var response struct {
			Intentional []pronunciationNote `json:"intentional_variants"`
			Prior       []pronunciationNote `json:"prior_variants"`
			Unreviewed  []glossaryLine      `json:"unreviewed"`
		}
		requireOK(t, json.Unmarshal(result.body, &response))
		if !slices.Equal(response.Intentional, []pronunciationNote{current}) || !slices.Equal(response.Unreviewed, unreviewed) {
			t.Errorf("%v did not distinguish intentional and unreviewed readings: %+v", args, response)
		}
		if args[0] == "terms" && !slices.Equal(response.Prior, prior) {
			t.Errorf("%v did not preserve the prior note and its evidence: %+v", args, response.Prior)
		}
	}
}
