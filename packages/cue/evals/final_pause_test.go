package evals_test

import (
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"testing"
)

const (
	finalPauseRate      = 48000
	finalPauseWordStart = 1670
	finalPauseWordEnd   = 1870
)

type finalPauseView struct {
	Cue         string   `json:"cue"`
	RequestedMS int      `json:"requested_ms"`
	Status      string   `json:"status"`
	AvailableMS *int     `json:"available_ms"`
	Evidence    string   `json:"evidence"`
	ListenArgs  []string `json:"listen_args"`
}

type finalPauseCheck struct {
	Jobs []struct {
		Job        string          `json:"job"`
		FinalPause json.RawMessage `json:"final_pause"`
	} `json:"jobs"`
	NextArgs []string `json:"next_args"`
}

func Test_CUE_354_FinalPauseUsesOnlyConsecutiveClosingCues(t *testing.T) {
	f := newFinalPauseProject(t, "integrated-scene@1")
	closing := finalPauseCue("let-it-settle", 800)
	resume := finalPauseCue("hold-the-ending", 2200)
	effect := sceneCue{ID: "latch", Kind: "sfx", Description: "A latch shuts", DurationMS: 200}
	doc := f.document(closing, resume)
	f.current = writeBookScene(t, f.current, "01", doc)
	f.assertNoPause(t, "01", missingRecording("performance"))

	wav := finalPauseWAV(100, false, 0)
	raw := f.importTake(t, "01", "reading", wav)
	f.verifyEnding(t, raw, finalPauseWordEnd, 100)
	t.Run("two closing pauses", func(t *testing.T) {
		finished := f.check(t, "01", currentRecording("performance", raw))
		assertFinalPause(t, finished, closing.ID, 3000, "short", "measured", 100)
	})

	for _, tc := range []struct {
		id  string
		doc sceneDocument
	}{
		{"followed-by-dialogue", f.document()},
		{"followed-by-effect", f.document(closing, effect)},
	} {
		t.Run(tc.id, func(t *testing.T) {
			f.current = writeBookScene(t, f.current, tc.id, tc.doc)
			take := f.importTake(t, tc.id, tc.id, wav)
			f.assertNoPause(t, tc.id, currentRecording("performance", take))
		})
	}
	t.Run("without a pause", func(t *testing.T) {
		doc := f.document()
		doc.Cues = slices.Delete(doc.Cues, 1, 2)
		f.current = writeBookScene(t, f.current, "no-pause", doc)
		take := f.importTake(t, "no-pause", "no-pause", wav)
		f.assertNoPause(t, "no-pause", currentRecording("performance", take))
	})
}

func Test_CUE_354_FinalPauseIsAbsentForLayeredScenes(t *testing.T) {
	f := newFinalPauseProject(t, "layered-scene@1")
	f.current = writeBookScene(t, f.current, "01", f.document(finalPauseCue("hold", 3000)))
	take := f.importTake(t, "01", "reading", finalPauseWAV(3000, false, 0))
	f.verifyEnding(t, take, finalPauseWordEnd, 3000)
	f.assertNoPause(t, "01", currentRecording("performance", take))
}

func Test_CUE_355_FinalPauseClassifiesTheHalfTimeBoundary(t *testing.T) {
	f := newFinalPauseProject(t, "integrated-scene@1")
	for _, tc := range []struct {
		name, status string
		roomToneMS   int
	}{
		{"one-tenth-second", "short", 100},
		{"just-below-half", "short", 1490},
		{"exactly-half", "met", 1500},
		{"all-requested", "met", 3000},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f.current = writeBookScene(t, f.current, tc.name, f.document(finalPauseCue("hold", 3000)))
			take := f.importTake(t, tc.name, tc.name, finalPauseWAV(tc.roomToneMS, false, 0))
			f.verifyEnding(t, take, finalPauseWordEnd, tc.roomToneMS)
			pause := f.check(t, tc.name, currentRecording("performance", take))
			assertFinalPause(t, pause, "hold", 3000, tc.status, "measured", tc.roomToneMS)
		})
	}
}

func Test_CUE_356_FinalPauseUsesOnlyTheSelectedLastDialogueMark(t *testing.T) {
	f := newFinalPauseProject(t, "integrated-scene@1")
	hold := finalPauseCue("hold", 3000)
	t.Run("last dialogue mark through continuous background", func(t *testing.T) {
		f.current = writeBookScene(t, f.current, "01", f.document(hold))
		wav := finalPauseWAV(3000, true, 0)
		take := f.importTake(t, "01", "reading", wav)
		other := f.importTake(t, "01", "spare", wav)
		if take.Digest != other.Digest {
			t.Fatal("the independently marked take must have identical bytes")
		}
		f.verifyEnding(t, take, finalPauseWordEnd, 0)
		f.mark(t, other, "answer", finalPauseWordStart, finalPauseWordEnd)
		f.mark(t, take, "lookout", 200, 620)
		t.Run("another take and earlier cue", func(t *testing.T) {
			assertFinalPause(t, f.check(t, "01", currentRecording("performance", take)), hold.ID, 3000, "unclear", "", 0)
		})

		f.mark(t, take, "answer", finalPauseWordStart, finalPauseWordEnd)
		t.Run("selected last dialogue", func(t *testing.T) {
			assertFinalPause(t, f.check(t, "01", currentRecording("performance", take)), hold.ID, 3000, "met", "mark", 3000)
		})

		t.Run("audio changed after marking", func(t *testing.T) {
			t.Cleanup(damageRetainedRecording(t, f.root, wav))
			result := f.assertNoPause(t, "01", recordingCheckJob{Job: "performance", Status: "failed_digest", Take: take.Ref})
			if result.Error.Code != "RECORDING_CHECK_FAILED" {
				t.Errorf("changed audio must be diagnosed: %s", result.body)
			}
			assertSceneErrorSubject(t, result, "scene:01")
		})
	})
	t.Run("effect follows marked dialogue", func(t *testing.T) {
		effect := sceneCue{ID: "latch", Kind: "sfx", Description: "A latch shuts", DurationMS: 200}
		f.current = writeBookScene(t, f.current, "latch", f.document(effect, hold))
		// Insert a loud event after the marked line and a fresh 100 ms of room tone.
		wav := finalPauseWAV(400, false, 0)
		_, _, pcm := readListenWAV(t, wav)
		effectStart, effectEnd := finalPauseWordEnd+100, finalPauseWordEnd+300
		for frame := pauseFrame(effectStart); frame < pauseFrame(effectEnd); frame++ {
			pcm[frame] = int16(7200 * (1 - 2*(frame%2)))
		}
		take := f.importTake(t, "latch", "latch", pcm16WAV(finalPauseRate, 1, pcm))
		f.verifyEnding(t, take, effectEnd, 100)
		f.mark(t, take, "answer", finalPauseWordStart, finalPauseWordEnd)
		assertFinalPause(t, f.check(t, "latch", currentRecording("performance", take)), hold.ID, 3000, "short", "measured", 100)
	})
	t.Run("mark confirms zero time remains", func(t *testing.T) {
		f.current = writeBookScene(t, f.current, "cutoff", f.document(hold))
		take := f.importTake(t, "cutoff", "cutoff", finalPauseWAV(0, false, 0))
		f.mark(t, take, "answer", finalPauseWordStart, take.DurationMS)
		assertFinalPause(t, f.check(t, "cutoff", currentRecording("performance", take)), hold.ID, 3000, "short", "mark", 0)
	})
}

func Test_CUE_357_FinalPauseWithoutTerminalQuietIsUnclear(t *testing.T) {
	f := newFinalPauseProject(t, "integrated-scene@1")
	for _, tc := range []struct {
		name       string
		tailMS     int
		background bool
	}{
		{"continuing-background", 3000, true},
		{"last-word-cutoff", 0, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			doc := f.document(finalPauseCue("hold", 3000))
			f.current = writeBookScene(t, f.current, tc.name, doc)
			take := f.importTake(t, tc.name, tc.name, finalPauseWAV(tc.tailMS, tc.background, 0))
			f.verifyEnding(t, take, finalPauseWordEnd, 0)
			// An estimated transcript timestamp is available but cannot confirm the end.
			f.current = importTranscript(t, f.current, take, transcriptSegment{
				finalPauseWordStart, finalPauseWordEnd, doc.Cues[2].Text,
			})
			assertFinalPause(t, f.check(t, tc.name, currentRecording("performance", take)), "hold", 3000, "unclear", "", 0)
		})
	}
}

func Test_CUE_358_FinalPauseListenUsesTheRealEndAndAnAudibleLeadIn(t *testing.T) {
	f := newFinalPauseProject(t, "integrated-scene@1")
	for _, tc := range []struct {
		name, status string
		tailMS       int
		background   bool
	}{
		{"measured", "short", 100, false},
		{"unclear", "unclear", 24000, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f.current = writeBookScene(t, f.current, tc.name, f.document(finalPauseCue("hold", 3000)))
			// The final frame lies beyond the last whole millisecond.
			take := f.importTake(t, tc.name, tc.name, finalPauseWAV(tc.tailMS, tc.background, 1))
			if take.Frames != pauseFrame(finalPauseWordEnd+tc.tailMS)+1 {
				t.Fatalf("fixture must retain its fractional final millisecond, got %+v", take)
			}
			if tc.background {
				f.verifyEnding(t, take, finalPauseWordEnd, 0)
			} else {
				f.verifyEnding(t, take, finalPauseWordEnd, tc.tailMS+1)
			}
			pause := f.check(t, tc.name, currentRecording("performance", take))
			if pause.Status != tc.status || len(pause.ListenArgs) == 0 {
				t.Fatalf("want a runnable listen action for a %s pause, got %+v", tc.status, pause)
			}
			caller := t.TempDir()
			args, start, end := pause.ListenArgs, -1, -1
			for len(args) > 0 && end < take.Frames {
				result := f.playback.reopen(t, caller, f.playback.now, args...)
				view := readListenResult(t, result)
				if view.Digest != take.Digest || view.SourceSampleRate != take.SampleRate ||
					view.StartFrame < 0 || view.EndFrame <= view.StartFrame || view.EndFrame > take.Frames {
					t.Fatalf("listen must play a valid interval of %s, got %+v", take.Ref, view)
				}
				if end < 0 {
					start = view.StartFrame
					if tc.background && view.StartFrame <= pauseFrame(finalPauseWordEnd) {
						t.Errorf("unclear playback must focus on the final seconds, started at frame %d", view.StartFrame)
					}
					if !tc.background && view.StartFrame >= pauseFrame(finalPauseWordStart) {
						t.Errorf("measured playback must start before the last word at frame %d, started at %d", pauseFrame(finalPauseWordStart), view.StartFrame)
					}
				} else if view.StartFrame != end {
					t.Fatalf("listen continuation started at %d, want %d", view.StartFrame, end)
				}
				wav := listenAudioURL(t, view.AudioURL)
				rate, channels, pcm := readListenWAV(t, wav)
				outputFrame := func(frame int) int { return ((frame-start)*rate + take.SampleRate - 1) / take.SampleRate }
				wantFrames := outputFrame(view.EndFrame) - outputFrame(view.StartFrame)
				if len(pcm)/channels != wantFrames {
					t.Errorf("listen returned %d frames for a %d-frame source interval at %d Hz, want %d output frames",
						len(pcm)/channels, view.EndFrame-view.StartFrame, rate, wantFrames)
				}
				args, end = view.NextArgs, view.EndFrame
			}
			if end != take.Frames || len(args) != 0 {
				t.Errorf("listen must finish at the real end (%d frames), got end %d and continuation %q", take.Frames, end, args)
			}
		})
	}
}

func Test_CUE_359_FinalPauseIsAdvisoryAndDescribesTheRawTake(t *testing.T) {
	for _, tc := range []struct {
		status, evidence string
		tailMS           int
		background       bool
	}{
		{"short", "measured", 100, false},
		{"unclear", "", 3000, true},
	} {
		t.Run(tc.status, func(t *testing.T) {
			f := newFinalPauseProject(t, "integrated-scene@1")
			f.current = writeBookScene(t, f.current, "01", f.document(finalPauseCue("hold", 3000)))
			raw := f.importTake(t, "01", "reading", finalPauseWAV(tc.tailMS, tc.background, 0))
			call := func(args ...string) commandResult { return f.call(t, args...) }
			approveTarget(t, f.current, call, raw.Ref)
			assertLedgerSuccess(t, call(heardReviewArgs(raw.Ref, raw.Digest, "Heard the opening syllables.", 200, 620)...), f.current)
			input := bellIssue(raw)
			input.ID, input.StartMS, input.EndMS = "rough-entrance", 200, 620
			issuePath := filepath.Join(t.TempDir(), "issue.json")
			writeIssueInput(t, issuePath, input)
			issue := readEditorialIssue(t, f.current, call("issue", raw.Scene, issuePath))

			status := call("status", raw.Scene)
			readApproval(t, f.current, status, raw.Ref, "approved")
			assertReviewCoverageFields(t, status.body, raw, "partial", pauseFrame(420))
			history, issues, next := call("history"), call("issues", issue.ID), call("next")
			result := call("check", raw.Scene)
			assertRecordingReport(t, f.current, "01", result, currentRecording("performance", raw))
			var report finalPauseCheck
			requireOK(t, json.Unmarshal(result.body, &report))
			if !slices.Contains(report.NextArgs, "review") || !slices.Contains(report.NextArgs, raw.Ref) {
				t.Errorf("the check must still offer the pending raw review of %s, got %q", raw.Ref, report.NextArgs)
			} else {
				page := readReviewPage(t, f.current, raw, f.playback.run(t, f.playback.now, report.NextArgs...))
				if page.Page != 1 {
					t.Errorf("partly heard first page should still be offered, got page %d", page.Page)
				}
			}
			assertEquivalentWorkflowResults(t, status, call("status", raw.Scene))
			assertEquivalentWorkflowResults(t, history, call("history"))
			assertEquivalentWorkflowResults(t, issues, call("issues", issue.ID))
			assertEquivalentWorkflowResults(t, next, call("next"))
			t.Run("raw take", func(t *testing.T) {
				assertFinalPause(t, readFinalPause(t, result), "hold", 3000, tc.status, tc.evidence, tc.tailMS)
			})

			// Insert silence after this scene in a program without modifying the raw take.
			f.current = writeBookScene(t, f.current, "next-scene", f.document())
			f.importTake(t, "next-scene", "next-reading", finalPauseWAV(0, false, 0))
			plan := sceneInput(t, map[string]int{"gap_ms": 3000})
			rendered := call("render", "program", plan)
			assertProjectResult(t, rendered, f.current)
			var program programRender
			requireOK(t, json.Unmarshal(rendered.body, &program))
			chapters := program.Manifest.Chapters
			if len(chapters) != 2 || chapters[0].Scene != raw.Scene || chapters[1].StartFrame-chapters[0].EndFrame != pauseFrame(3000) {
				t.Fatalf("fixture program must leave 3000 ms after the scene, got %+v", chapters)
			}
			t.Run("after rendering program silence", func(t *testing.T) {
				assertFinalPause(t, f.check(t, "01", currentRecording("performance", raw)), "hold", 3000, tc.status, tc.evidence, tc.tailMS)
			})

			// Then extend the selected scene's committed edit with three seconds of silence.
			editPath := filepath.Join(t.TempDir(), "add-room.star")
			writeStory(t, editPath, `scene = project.scene("01")
scene.set_edit(audio.join([scene.edit.audio, audio.silence(3000)]))
`)
			f.current = assertSceneWrite(t, f.current, call(workingApplyArgs("add-room", "Give the ending room in the edit.", editPath)...))
			master := call("master", raw.Scene)
			assertProjectResult(t, master, f.current)
			var mixed mixArtifact
			requireOK(t, json.Unmarshal(master.body, &mixed))
			if mixed.Manifest.Frames != raw.Frames+pauseFrame(3000) {
				t.Fatalf("fixture edit must have a 3000 ms extension, got %+v", mixed.Manifest)
			}

			assertFinalPause(t, f.check(t, "01", currentRecording("performance", raw)), "hold", 3000, tc.status, tc.evidence, tc.tailMS)
		})
	}
}

type finalPauseProject struct {
	root, source string
	current      projectIdentity
	playback     playbackFixture
}

func newFinalPauseProject(t *testing.T, strategy string) finalPauseProject {
	t.Helper()
	root, current, source := sceneBookProject(t, strategy)
	return finalPauseProject{root, source, current, newClipPlayback(t)}
}

func (f finalPauseProject) call(t *testing.T, args ...string) commandResult {
	t.Helper()
	return f.playback.run(t, f.playback.now, append([]string{"--project", f.root}, args...)...)
}

func (f finalPauseProject) document(ending ...sceneCue) sceneDocument {
	doc := readyScene(f.source)
	doc.Cues = append([]sceneCue{
		{ID: "lookout", Kind: "dialogue", Voice: "dispatcher", Text: "The harbor is quiet."},
		finalPauseCue("thinking", 1100),
		doc.Cues[1],
	}, ending...)
	doc.Turns = append([]sceneTurn{{Cue: "lookout", Delivery: "A low report"}}, doc.Turns...)
	return doc
}

func finalPauseCue(id string, durationMS int) sceneCue {
	return sceneCue{ID: id, Kind: "pause", Description: "Leave space after the line", DurationMS: durationMS}
}

func pauseFrame(ms int) int { return ms * finalPauseRate / 1000 }

// Every take uses the same two voiced bursts and the same sample clock. Room tone
// is about -60 dBFS RMS. The continuing background stays above -42 dBFS RMS.
func finalPauseWAV(tailMS int, background bool, extraFrames int) []byte {
	pcm := make([]int16, pauseFrame(finalPauseWordEnd+tailMS)+extraFrames)
	for frame := range pcm {
		room := 32
		if background {
			room = 480
		}
		pcm[frame] = int16(room * (1 - 2*(frame%2)))
		millisecond := frame / pauseFrame(1)
		if millisecond >= 200 && millisecond < 620 || millisecond >= finalPauseWordStart && millisecond < finalPauseWordEnd {
			seconds := float64(frame) / finalPauseRate
			shape := 0.8 + 0.2*math.Sin(2*math.Pi*13*seconds)
			pcm[frame] += int16(shape * (6000*math.Sin(2*math.Pi*170*seconds) + 1800*math.Sin(2*math.Pi*680*seconds)))
		}
	}
	return pcm16WAV(finalPauseRate, 1, pcm)
}

func (f *finalPauseProject) importTake(t *testing.T, scene, id string, wav []byte) recordingView {
	t.Helper()
	path := filepath.Join(t.TempDir(), "reading.wav")
	requireOK(t, os.WriteFile(path, wav, 0o600))
	var take recordingView
	f.current, take = importRecording(t, f.current, path, scene, "performance", id)
	requireOK(t, os.Remove(path))
	return take
}

func (f finalPauseProject) verifyEnding(t *testing.T, take recordingView, quietStart, quietMS int) {
	t.Helper()
	result := f.call(t, "analyze", take.Ref)
	analysis := readSignalAnalysis(t, result)
	assertAnalysisInterval(t, analysis, finalPauseRate, 0, take.Frames)
	spans := analysis.QuietSpans
	if quietMS == 0 {
		if slices.ContainsFunc(spans, func(span analysisSpan) bool { return span.EndMS == take.DurationMS }) {
			t.Fatalf("fixture must contain no terminal quiet, got %+v", spans)
		}
		return
	}
	want := analysisSpan{quietStart, quietStart + quietMS}
	if len(spans) == 0 || spans[len(spans)-1] != want || want.EndMS != take.DurationMS {
		t.Fatalf("fixture must end in the quiet interval %+v, got %+v", want, spans)
	}
}

func (f *finalPauseProject) mark(t *testing.T, take recordingView, cue string, start, end int) {
	t.Helper()
	result := f.call(t, "mark", take.Ref, cue, strconv.Itoa(start), strconv.Itoa(end), "--sha", take.Digest)
	f.current = assertSceneWrite(t, f.current, result)
}

func (f finalPauseProject) check(t *testing.T, scene string, job recordingCheckJob) finalPauseView {
	t.Helper()
	result := f.call(t, "check", "scene:"+scene)
	assertRecordingReport(t, f.current, scene, result, job)
	return readFinalPause(t, result)
}

func (f finalPauseProject) assertNoPause(t *testing.T, scene string, job recordingCheckJob) commandResult {
	t.Helper()
	result := f.call(t, "check", "scene:"+scene)
	assertRecordingReport(t, f.current, scene, result, job)
	if field := finalPauseField(t, result); len(field) != 0 {
		t.Errorf("check must omit final_pause for scene %s, got %s", scene, field)
	}
	return result
}

func finalPauseField(t *testing.T, result commandResult) json.RawMessage {
	t.Helper()
	var report finalPauseCheck
	requireOK(t, json.Unmarshal(result.body, &report))
	for _, job := range report.Jobs {
		if job.Job == "performance" {
			return job.FinalPause
		}
	}
	t.Fatalf("check omitted the performance job: %s", result.body)
	return nil
}

func readFinalPause(t *testing.T, result commandResult) finalPauseView {
	t.Helper()
	field := finalPauseField(t, result)
	if len(field) == 0 || string(field) == "null" {
		t.Fatalf("usable integrated take with a closing pause has no final_pause: %s", result.body)
	}
	var pause finalPauseView
	requireOK(t, json.Unmarshal(field, &pause))
	if pause.Status == "unclear" {
		var fields map[string]json.RawMessage
		requireOK(t, json.Unmarshal(field, &fields))
		for _, key := range []string{"available_ms", "evidence"} {
			if _, ok := fields[key]; ok {
				t.Errorf("unclear final_pause must omit %s, got %s", key, field)
			}
		}
	}
	return pause
}

func assertFinalPause(t *testing.T, pause finalPauseView, cue string, requested int, status, evidence string, available int) {
	t.Helper()
	if pause.Cue != cue || pause.RequestedMS != requested || pause.Status != status || pause.Evidence != evidence {
		t.Errorf("want final pause %q requesting %d ms with status %q and evidence %q, got %+v",
			cue, requested, status, evidence, pause)
	}
	if evidence != "" && (pause.AvailableMS == nil || *pause.AvailableMS != available) {
		t.Errorf("want %d ms available for %s, got %+v", available, cue, pause)
	}
}

func Test_CUE_354_OnlyAudibleCuesCancelClosingPause(t *testing.T) {
	f := newFinalPauseProject(t, "integrated-scene@1")
	hold := finalPauseCue("hold", 3000)
	for _, kind := range []string{"music", "ambience"} {
		t.Run(kind, func(t *testing.T) {
			tail := sceneCue{ID: "tail", Kind: kind, Description: "The sea rises", DurationMS: 800}
			f.current = writeBookScene(t, f.current, kind, f.document(hold, tail))
			take := f.importTake(t, kind, kind, finalPauseWAV(100, false, 0))
			job := currentRecording("performance", take)
			if kind == "ambience" {
				f.assertNoPause(t, kind, job)
				return
			}
			assertFinalPause(t, f.check(t, kind, job), hold.ID, 3000, "short", "measured", 100)
		})
	}
}

func Test_CUE_380_MusicPreservesLastMarkAndConsecutivePauses(t *testing.T) {
	f := newFinalPauseProject(t, "integrated-scene@1")
	first, last := finalPauseCue("hold", 3000), finalPauseCue("linger", 1000)
	music := sceneCue{ID: "theme", Kind: "music", Description: "Closing theme", DurationMS: 800}
	for _, tc := range []struct {
		name   string
		ending []sceneCue
	}{
		{"plain", []sceneCue{first, last}},
		{"before", []sceneCue{music, first, last}},
		{"between", []sceneCue{first, music, last}},
		{"after", []sceneCue{first, last, music}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f.current = writeBookScene(t, f.current, tc.name, f.document(tc.ending...))
			take := f.importTake(t, tc.name, tc.name, finalPauseWAV(3000, true, 0))
			f.mark(t, take, "answer", finalPauseWordStart, finalPauseWordEnd)
			pause := f.check(t, tc.name, currentRecording("performance", take))
			assertFinalPause(t, pause, first.ID, 4000, "met", "mark", 3000)
		})
	}
}
