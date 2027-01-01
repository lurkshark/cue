package evals_test

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

type reusePlanJob struct {
	Job, Action, Reason, Digest string
	RequestStatus               string `json:"request_status"`
	RequestTake                 string `json:"request_take"`
}

func plannedReuseJob(t *testing.T, root, scene, job string) reusePlanJob {
	t.Helper()
	plan := evalAt[struct {
		Scenes []struct {
			Scene string
			Jobs  []reusePlanJob
		}
	}](t, root, previewTime, planAll)
	for _, row := range plan.Scenes {
		if row.Scene == "scene:"+scene {
			for _, item := range row.Jobs {
				if item.Job == job {
					return item
				}
			}
		}
	}
	t.Fatalf("plan omitted scene %s job %s: %+v", scene, job, plan)
	return reusePlanJob{}
}

func requireRecordingMatch(t *testing.T, got reusePlanJob, take string, statuses ...string) {
	t.Helper()
	if !slices.Contains(statuses, got.RequestStatus) || got.RequestTake != take {
		t.Errorf("job %s reported status %q and take %q, want one of %v and take %q", got.Job, got.RequestStatus, got.RequestTake, statuses, take)
	}
}

func reuseFixture(t *testing.T) string {
	t.Helper()
	root := recordingProject(t, "layered-scene@2", `voice.set_provider_voice("offline-keeper")`)
	setOrderBudget(t, root, previewTime, 100000)
	return root
}

func submitReusableRecording(t *testing.T, root, requests, label string) submittedPart {
	t.Helper()
	order := createOrder(t, root, previewTime, requests, label)
	authorizeSubmit(t, root, order, *order.Estimate)
	result := submitAt(t, root, order, previewTime, checkedSpeech(t, http.StatusOK, "audio/mpeg", fixtureSpeech(t)))
	orderSubmittedParts(t, result, true)
	return assertSubmitState(t, result, order.Parts[0], "recorded")
}

func takeExpression(ref string) string {
	return fmt.Sprintf("project.take(%q)", strings.TrimPrefix(ref, "take:"))
}

func Test_CUE_600_VerifiedReceiptAndRetainedBytesAreBothRequired(t *testing.T) {
	root := reuseFixture(t)
	requireRecordingMatch(t, plannedReuseJob(t, root, "07", "performance"), "", "missing")
	original := submitReusableRecording(t, root, performanceRequests, "Record the keeper's first reading")
	audio := fixtureSpeech(t)
	checkProviderTake(t, root, original, audio)
	requireRecordingMatch(t, plannedReuseJob(t, root, "07", "performance"), original.Take, "recorded", "matched")
	commitIntake(t, root, decisionLineEdit, "Change the current request")
	requireRecordingMatch(t, plannedReuseJob(t, root, "07", "performance"), "", "out_of_date", "stale")
	commitIntake(t, root, authoringScene+`.line("opening").set_text("The lantern is moving.")`, "Restore the original request")

	// Corrupt the stored receipt independently of the intact audio. Only this
	// fault injection accesses the catalog. All creation and observations use Cue.
	db := openCatalogFixture(t, root)
	var originalProvider string
	requireOK(t, db.QueryRow("SELECT provider FROM recording_receipts WHERE take_id = ?", strings.TrimPrefix(original.Take, "take:")).Scan(&originalProvider))
	_, err := db.Exec("UPDATE recording_receipts SET provider = ? WHERE take_id = ?", "different-provider", strings.TrimPrefix(original.Take, "take:"))
	requireOK(t, err)
	requireRecordingMatch(t, plannedReuseJob(t, root, "07", "performance"), "", "damaged", "invalid")
	checkProviderTake(t, root, original, audio)
	_, err = db.Exec("UPDATE recording_receipts SET provider = ? WHERE take_id = ?", originalProvider, strings.TrimPrefix(original.Take, "take:"))
	requireOK(t, err)
	requireRecordingMatch(t, plannedReuseJob(t, root, "07", "performance"), original.Take, "recorded", "matched")
	damageDeliveryOriginals(t, findRetainedAudio(t, root, audio), false)
	requireRecordingMatch(t, plannedReuseJob(t, root, "07", "performance"), "", "damaged", "invalid")
}

func Test_CUE_600_ImportedAudioPlaysWithUnknownRequestMatch(t *testing.T) {
	root := reuseFixture(t)
	path, original := recordingWAV(t, t.TempDir(), "external.wav", 2, 48*220, 900)
	commitRecording(t, root, "07", "performance", "external", path)
	if frames := evalAt[int](t, root, previewTime, `project.take("external").audio.frames`); frames != 48*220 {
		t.Errorf("imported take has %d playable frames, want %d", frames, 48*220)
	}
	if digest := evalAt[string](t, root, previewTime, `project.take("external").digest`); digest != bytesDigest(original) {
		t.Errorf("imported take digest = %q, want original digest", digest)
	}
	requireRecordingMatch(t, plannedReuseJob(t, root, "07", "performance"), "", "unknown", "unassessed")
}

func Test_CUE_601_RestoredTextOrDirectionFindsEarlierUnselectedTake(t *testing.T) {
	for _, change := range []struct{ name, edit, restore string }{
		{"text", decisionLineEdit, authoringScene + `.line("opening").set_text("The lantern is moving.")`},
		{"direction", keeperVoice + `.set_direction("A sharp and hurried whisper")`, keeperVoice + `.set_direction("Quiet and deliberate")`},
	} {
		t.Run(change.name, func(t *testing.T) {
			root := reuseFixture(t)
			earlier := submitReusableRecording(t, root, performanceRequests, "Record the original request")
			before := plannedReuseJob(t, root, "07", "performance")
			commitIntake(t, root, change.edit, "Change the model-facing reading")
			later := submitReusableRecording(t, root, performanceRequests, "Record the revised request")
			revised := plannedReuseJob(t, root, "07", "performance")
			if earlier.Take == later.Take || before.Digest == "" || revised.Digest == before.Digest {
				t.Fatalf("expected two distinct takes and request digests, got %+v/%+v and %+v/%+v", earlier, later, before, revised)
			}
			commitIntake(t, root, authoringScene+fmt.Sprintf(`.select_take("performance", %s)`, takeExpression(later.Take)), "Keep the revised reading selected")
			commitIntake(t, root, change.restore, "Restore the earlier recording inputs")
			after := plannedReuseJob(t, root, "07", "performance")
			requireRecordingMatch(t, after, earlier.Take, "recorded", "matched")
			if after.Action != "reuse" || after.Digest != before.Digest || !containsExactValue(evalAt[json.RawMessage](t, root, previewTime, selectedPerformance+".summary()"), later.Take) {
				t.Errorf("restoring the %s did not preserve the selection and rediscover the earlier request: %+v", change.name, after)
			}
			sample, _ := recordingWAV(t, t.TempDir(), "listening.wav", 2, 48*200, 470)
			addKeeperSample(t, root, sample, "A private listening sample")
			replacePerformance(t, root, `scene.edit.audio.gain(-3)`, "Lower the local performance edit")
			if unchanged := plannedReuseJob(t, root, "07", "performance"); unchanged != after {
				t.Errorf("listening sample or edit changed the request match: %+v to %+v", after, unchanged)
			}
		})
	}
}

func Test_CUE_601_GenerationReferenceImpactNamesOnlyScenesWithThatVoice(t *testing.T) {
	root := recordingProject(t, "integrated-scene@2", `
caller = project.add_voice("caller", name="Caller", direction="Clear")
second = project.add_scene("08", title="A second signal", source=story)
second.set_beat("The caller takes over.")
second.say(caller, "There is a signal on the other pier.", id="call")
third = project.add_scene("09", title="The reply", source=story)
third.set_beat("The keeper responds.")
third.say(voice, "I can see the signal from here.", id="reply")
`)
	permittedPlanningReference(t, root)
	setOrderBudget(t, root, previewTime, 100000)
	recorded := submitReusableRecording(t, root, keeperRequests, "Record the keeper before changing the reference")
	path, _ := recordingWAV(t, t.TempDir(), "other-reference.wav", 2, 48*2300, 750)
	staged := decodePreview(t, runRecordingScript(t, root, "", setKeeperReference+"\nreport(project.impact())", "reference="+path))
	var impact planningImpact
	requireOK(t, json.Unmarshal(staged.Reports[0], &impact))
	var affected []string
	for _, change := range impact.Recordings {
		if change.Job != "performance" || change.BeforeRequestDigest == change.AfterRequestDigest {
			t.Errorf("changing the reference flagged a job without a changed performance request: %+v", change)
		}
		affected = append(affected, change.Scene)
	}
	slices.Sort(affected)
	if want := []string{"scene:07", "scene:09"}; !slices.Equal(affected, want) {
		t.Errorf("changing keeper reference affected %v, want %v: %s", affected, want, staged.Reports[0])
	}
	receiptOf(t, applyGenerationPermissions(t, root, onlyChange(t, staged).ID, "Permit the replacement synthetic reference", "keeper"))
	requireRecordingMatch(t, plannedReuseJob(t, root, "07", "performance"), "", "out_of_date", "stale")
	if refs := evalAt[map[string]string](t, root, previewTime, takeExpression(recorded.Take)+".request.voice_refs"); len(refs) != 1 || refs["keeper"] == "" {
		t.Errorf("historical take lost its earlier reference: %v", refs)
	}
}

func Test_CUE_607_CrossSceneReuseAndPendingMakeNoNewPurchase(t *testing.T) {
	for _, pending := range []bool{false, true} {
		t.Run(fmt.Sprintf("pending=%t", pending), func(t *testing.T) {
			root := pricedOrderProject(t)
			commitIntake(t, root, addProgramScene("08", "")+`scene.effect("echo", description="A copper bell with a clear ring", id="echo", duration_ms=400)`, "Place the same provider input in another scene")
			const echoRequests = `[r for r in production.compile(project.scene("08")) if r.job == "echo"]`
			request := evalAt[explicitRequest](t, root, previewTime, requestFields(echoRequests)+"[0]")
			if same := evalAt[bool](t, root, previewTime, bellRequests+`[0].digest == `+echoRequests+`[0].digest`); !same || request.Action != "record" {
				t.Fatalf("cross-scene fixture must begin as an identical purchasable request: %+v", request)
			}
			first := createOrder(t, root, previewTime, bellRequests, "Original effect")
			existing := createOrder(t, root, previewTime, echoRequests, "Prepared duplicate with no spending grant")
			setOrderBudget(t, root, previewTime, 1000)
			authorizeSubmit(t, root, first, 1000)
			firstResult := submitAt(t, root, first, previewTime, func(req *http.Request) (*http.Response, error) {
				if _, err := speechRequest(req); err != nil {
					return nil, err
				}
				if pending {
					return nil, io.ErrUnexpectedEOF
				}
				return speechResponse(http.StatusOK, "audio/mpeg", fixtureSpeech(t)), nil
			})
			var wantTake string
			want := "pending"
			if pending {
				orderSubmittedParts(t, firstResult, false)
			} else {
				orderSubmittedParts(t, firstResult, true)
				want, wantTake = "reuse", assertSubmitState(t, firstResult, first.Parts[0], "recorded").Take
			}
			job := plannedReuseJob(t, root, "08", "echo")
			if job.Action != want || job.Digest != request.Digest || job.RequestTake != wantTake {
				t.Errorf("cross-scene plan job = %+v, want action %q and take %q", job, want, wantTake)
			}
			current := evalAt[explicitRequest](t, root, previewTime, requestFields(echoRequests)+"[0]")
			if current.Action != want {
				t.Errorf("compiled action = %q, want %q", current.Action, want)
			}
			plan := evalAt[recordingPlan](t, root, previewTime, `production.plan(scenes=[project.scene("08")])`)
			newDialogue := plan.scene(t, "scene:08").job(t, "performance")
			if newDialogue.Estimate == nil || newDialogue.Reserve == nil {
				t.Fatal("fixture lost its independent new dialogue estimate")
			}
			requirePlanAmount(t, "estimate without the existing effect", plan.PurchaseEstimate, *newDialogue.Estimate)
			requirePlanAmount(t, "reserve without the existing effect", plan.PurchaseReserve, *newDialogue.Reserve)

			next := createOrder(t, root, previewTime, echoRequests, "Inspect the duplicate after the send")
			requirePlanAmount(t, "duplicate order estimate", next.Estimate, 0)
			requirePlanAmount(t, "duplicate order reserve", next.Reserve, 0)
			if part := next.Parts[0]; part.State != want && !(want == "reuse" && part.State == "reused") {
				t.Errorf("duplicate order part = %+v, want %s", part, want)
			}
			for _, order := range []orderEstimate{existing, next} {
				finished := submitAt(t, root, order, previewTime.Add(orderExpiry+time.Hour), rejectSubmitTraffic(t))
				part, raw := submitResultPart(t, finished, order.Parts[0])
				if pending {
					if part.State != "pending" && !strings.Contains(string(raw), first.Parts[0].reference()) {
						t.Errorf("unsettled duplicate must be pending or name the existing part: %s", raw)
					}
				} else if part.Take != wantTake || part.State != "reused" && part.State != "reuse" {
					t.Errorf("intact audio must be reused without a grant, remaining budget or provider call: %s", raw)
				}
			}
			commitIntake(t, root, `project.scene("08").set_title("")`, "Return the duplicate scene to draft")
			if status := evalAt[string](t, root, previewTime, `project.scene("08").status`); status != "draft" {
				t.Fatalf("fixture must make fresh purchases in the duplicate scene ineligible, got %q", status)
			}
			if blocked := evalAt[explicitRequest](t, root, previewTime, requestFields(echoRequests)+"[0]"); blocked.Action != want {
				t.Errorf("draft scene hid the existing %s result: %+v", want, blocked)
			}
			assertOrderBudget(t, readOrderBudget(t, root, previewTime), 1000, 0, 1000, 0, 0)
		})
	}
}

func Test_CUE_608_SelectedJobsAndHistoricalRequestExposeExactReferences(t *testing.T) {
	root := recordingProject(t, "integrated-scene@2", `
caller = project.add_voice("caller", name="Caller", direction="Steady")
scene.say(caller, "The harbor is waiting for our reply.", id="reply")
`)
	setOrderBudget(t, root, previewTime, 100000)
	first, firstAudio := recordingWAV(t, t.TempDir(), "keeper.wav", 2, 48*2100, 2200)
	second, secondAudio := recordingWAV(t, t.TempDir(), "caller.wav", 2, 48*2400, 1400)
	change := saveRecordingScript(t, root, "", setKeeperReference+"\n"+`project.voice("caller").set_reference(files["caller"].audio)`, "reference="+first, "caller="+second)
	receiptOf(t, applyGenerationPermissions(t, root, change.ID, "Permit both synthetic references", "keeper", "caller"))
	_, keeperPrepared := preparedVoiceAudio(t, first, firstAudio)
	_, callerPrepared := preparedVoiceAudio(t, second, secondAudio)
	var sent planningSeedInput
	order := createOrder(t, root, previewTime, keeperRequests, "Record two reference voices together")
	authorizeSubmit(t, root, order, *order.Estimate)
	audio := fixtureSpeech(t)
	result := submitAt(t, root, order, previewTime, func(req *http.Request) (*http.Response, error) {
		body, err := speechRequest(req)
		if err == nil {
			err = json.Unmarshal(body, &sent)
		}
		return speechResponse(http.StatusOK, "audio/mpeg", audio), err
	})
	orderSubmittedParts(t, result, true)
	recorded := assertSubmitState(t, result, order.Parts[0], "recorded")
	var sentDigests []string
	for _, reference := range sent.References {
		encoded, isWAV := strings.CutPrefix(reference.Audio.Data, "data:audio/wav;base64,")
		if !isWAV {
			t.Fatalf("provider reference must be prepared WAV audio")
		}
		data, err := base64.StdEncoding.DecodeString(encoded)
		requireOK(t, err)
		sentDigests = append(sentDigests, bytesDigest(data))
	}
	if len(sentDigests) != 2 || !slices.Contains(sentDigests, bytesDigest(keeperPrepared)) || !slices.Contains(sentDigests, bytesDigest(callerPrepared)) {
		t.Fatalf("provider received reference digests %v, want both permitted prepared digests", sentDigests)
	}
	request := takeExpression(recorded.Take) + ".request"
	got := evalAt[struct {
		Digest    string
		VoiceRefs map[string]string `json:"voice_refs"`
	}](t, root, previewTime, `{"digest": `+request+`.digest, "voice_refs": `+request+`.voice_refs}`)
	wantDigest := evalAt[string](t, root, previewTime, keeperRequests+"[0].digest")
	if got.Digest != wantDigest || len(got.VoiceRefs) != 2 || got.VoiceRefs["keeper"] != bytesDigest(keeperPrepared) || got.VoiceRefs["caller"] != bytesDigest(callerPrepared) {
		t.Errorf("historical request = %+v, want %s and both prepared digests", got, wantDigest)
	}
	path, _ := recordingWAV(t, t.TempDir(), "imported.wav", 2, 48*210, 700)
	commitRecording(t, root, "07", "performance", "external", path)
	if missing := evalAt[json.RawMessage](t, root, previewTime, `project.take("external").request`); string(missing) != "null" {
		t.Errorf("imported take request = %s, want None", missing)
	}
}

func Test_CUE_608_SelectedTakesContainEveryJobOnce(t *testing.T) {
	root := pricedOrderProject(t)
	setOrderBudget(t, root, previewTime, 10000)
	path, _ := recordingWAV(t, t.TempDir(), "external.wav", 2, 48*220, 700)
	commitRecording(t, root, "07", "performance", "external", path)
	commitRecording(t, root, "07", "performance", "other", path)
	bell := submitReusableRecording(t, root, bellRequests, "Record the bell")
	selected := evalAt[json.RawMessage](t, root, previewTime, authoringScene+".selected_takes")
	var selectedRows any
	requireOK(t, json.Unmarshal(selected, &selectedRows))
	count := 0
	switch rows := selectedRows.(type) {
	case []any:
		count = len(rows)
	case map[string]any:
		count = len(rows)
	}
	if count != 2 || !containsExactValue(selected, "take:external") || !containsExactValue(selected, bell.Take) || containsExactValue(selected, "take:other") {
		t.Errorf("selected takes should contain the chosen performance and bell exactly once, got %s", selected)
	}
}

func Test_CUE_609_DamagedAndMissingPaidAudioOnlyAllowAnExplicitReplacement(t *testing.T) {
	for _, missing := range []bool{false, true} {
		t.Run(fmt.Sprintf("missing=%t", missing), func(t *testing.T) {
			root := pricedOrderProject(t)
			setOrderBudget(t, root, previewTime, 10000)
			original := submitReusableRecording(t, root, bellRequests, "Buy the original sound")
			originalAudio := fixtureSpeech(t)
			files := findRetainedAudio(t, root, originalAudio)
			// An empty ID3v2 tag changes the returned file identity without
			// introducing another fixture or changing its synthetic samples.
			tag := []byte{'I', 'D', '3', 4, 0, 0, 0, 0, 0, 0}
			replacementAudio := append(tag, originalAudio...)
			damageDeliveryOriginals(t, files, missing)
			job := plannedReuseJob(t, root, "07", "bell")
			if job.Action != "blocked" {
				t.Errorf("damaged paid recording is %q, want blocked: %+v", job.Action, job)
			}
			compiled := evalAt[struct{ Action, Reason string }](t, root, previewTime, `{"action": `+bellRequests+`[0].action, "reason": `+bellRequests+`[0].reason}`)
			for _, view := range []struct{ name, action, reason string }{
				{"plan", job.Action, job.Reason},
				{"compile", compiled.Action, compiled.Reason},
			} {
				named := slices.ContainsFunc(files, func(file string) bool { return strings.Contains(view.reason, filepath.Base(file)) })
				if view.action != "blocked" || !named {
					t.Errorf("%s must block and name the missing or damaged file %v: %+v", view.name, files, view)
				}
			}
			refused := runRecordingScript(t, root, "", "report("+orderExpression(bellRequests, "Accidental duplicate")+".summary())")
			if refused.status == 0 {
				candidate := reportOrder(t, decodePreview(t, refused))
				if len(candidate.Parts) != 1 || candidate.Parts[0].State != "blocked" {
					t.Errorf("order accepted a damaged paid job without explicit replacement: %s", refused.body)
				}
			}
			_, prepared := preview(t, root, previewTime, "report(production.order("+bellRequests+`, label="Replace paid recording", replace_damaged=True).summary())`)
			replacement := reportOrder(t, prepared)
			if len(replacement.Parts) != 1 {
				t.Fatalf("expected one replacement part, got %+v", replacement)
			}
			authorizeSubmit(t, root, replacement, 1000)
			var sent atomic.Int32
			transport := offlineTransport(func(req *http.Request) (*http.Response, error) {
				_, err := speechRequest(req)
				sent.Add(1)
				return speechResponse(http.StatusOK, "audio/mpeg", replacementAudio), err
			})
			result := submitAt(t, root, replacement, previewTime, transport)
			orderSubmittedParts(t, result, true)
			part := assertSubmitState(t, result, replacement.Parts[0], "recorded")
			if part.Take == "" || part.Take == original.Take || sent.Load() != 1 {
				t.Errorf("explicit replacement did not buy one new take: %+v and %d calls", part, sent.Load())
			}
			_, refreshed := preview(t, root, previewTime, "report(production.order("+bellRequests+`, label="Check the repaired job", replace_damaged=True).summary())`)
			rechecked := reportOrder(t, refreshed)
			requirePlanAmount(t, "repaired job must not incur a third estimate", rechecked.Estimate, 0)
			again := submitAt(t, root, replacement, previewTime, rejectSubmitTraffic(t))
			orderSubmittedParts(t, again, true)
			if updated, _ := submitResultPart(t, again, replacement.Parts[0]); updated.Take != part.Take {
				t.Errorf("retry changed replacement take from %q to %q", part.Take, updated.Take)
			}
			checkProviderTake(t, root, part, replacementAudio)
			assertOrderBudget(t, readOrderBudget(t, root, previewTime), 10000, 0, 2000, 8000, 0)
			for _, file := range files {
				requireOK(t, os.WriteFile(file, originalAudio, 0o600))
			}
			if selected := evalAt[string](t, root, previewTime, authoringScene+`.take("bell").ref`); selected != original.Take {
				t.Fatalf("replacement changed the existing selection from %q to %q", original.Take, selected)
			}
			commitIntake(t, root, authoringScene+fmt.Sprintf(`.select_take("bell", %s)`, takeExpression(part.Take)), "Select the replacement before comparing both takes")
			commitIntake(t, root, authoringScene+fmt.Sprintf(`.select_take("bell", %s)`, takeExpression(original.Take)), "Select the restored original")
			requireRecordingMatch(t, plannedReuseJob(t, root, "07", "bell"), original.Take, "recorded", "matched")
			commitIntake(t, root, authoringScene+fmt.Sprintf(`.select_take("bell", %s)`, takeExpression(part.Take)), "Select the valid replacement")
			requireRecordingMatch(t, plannedReuseJob(t, root, "07", "bell"), part.Take, "recorded", "matched")
			// If selection has no receipt, the earliest valid receipt wins.
			imported, _ := recordingWAV(t, t.TempDir(), "local-bell.wav", 2, 48*240, 700)
			commitRecording(t, root, "07", "bell", "local-bell", imported)
			commitIntake(t, root, authoringScene+`.select_take("bell", project.take("local-bell"))`, "Compare an imported sound")
			requireRecordingMatch(t, plannedReuseJob(t, root, "07", "bell"), original.Take, "recorded", "matched")
		})
	}
}
