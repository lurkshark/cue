package evals_test

import (
	"encoding/json"
	"reflect"
	"slices"
	"testing"
	"time"
)

func Test_CUE_246_QualifiedCheckReportsSceneJobsWhileAnotherChapterIsUnfinished(t *testing.T) {
	for _, scene := range []string{"program", "quay"} {
		t.Run(scene, func(t *testing.T) {
			// Leave the opening draft unfinished. It cannot be rendered as part of a program.
			_, current, source := sceneBookProject(t, "layered-scene@1")
			current = writeBookScene(t, current, scene, readyScene(source))
			inputs := t.TempDir()
			performance := writeRecordingWAV(t, inputs, "reading.wav", 2400)
			current, take := importRecording(t, current, performance, scene, "performance", "reading")
			selector := "scene:" + scene

			t.Run("missing sound recording", func(t *testing.T) {
				checked := runRecordingCommand(t, "check", selector)
				if checked.Error.Code != "RECORDING_CHECK_FAILED" {
					t.Errorf("missing recording must give RECORDING_CHECK_FAILED, got %s", checked.body)
				}
				assertSceneErrorSubject(t, checked, selector)
				assertRecordingReport(t, current, scene, checked,
					currentRecording("performance", take), missingRecording("chime"))
			})

			t.Run("playable recordings", func(t *testing.T) {
				chime := writeRecordingWAV(t, inputs, "chime.wav", 1200)
				current, effect := importRecording(t, current, chime, scene, "chime", "sound")
				offline := playbackFixture{cache: t.TempDir(), now: time.UnixMilli(1900000000000)}
				checked := offline.run(t, offline.now, "check", selector)
				assertRecordingReport(t, current, scene, checked,
					currentRecording("performance", take), currentRecording("chime", effect))
				if scene != "program" {
					assertEquivalentWorkflowResults(t, checked, offline.run(t, offline.now, "check", scene))
				}
				followQualifiedCheckReview(t, offline, current, take, checked)
			})
		})
	}
}

func Test_CUE_246_ResumeOpensTheFirstSceneRecordingCheck(t *testing.T) {
	for _, tc := range []struct{ first, second, selector string }{
		{"program", "quay", "scene:program"},
		{"quay", "program", "quay"},
	} {
		t.Run(tc.first, func(t *testing.T) {
			_, current, source := sceneBookProject(t, "integrated-scene@1")
			current = assertSceneWrite(t, current, runRecordingCommand(t, "retire", "scene:01",
				"--base", current.Revision, "--reason", "Open with the harbor watch"))
			current = writeBookScene(t, current, tc.first, readyScene(source))
			current = writeBookScene(t, current, tc.second, readyScene(source))
			inputs := t.TempDir()
			first := writeRecordingWAV(t, inputs, "first.wav", 3100)
			second := writeRecordingWAV(t, inputs, "second.wav", 1700)
			current, take := importRecording(t, current, first, tc.first, "performance", "first")
			current, _ = importRecording(t, current, second, tc.second, "performance", "second")
			offline := playbackFixture{cache: t.TempDir(), now: time.UnixMilli(1900000000000)}

			t.Run("follow next_args", func(t *testing.T) {
				next := offline.run(t, offline.now, "next")
				assertProjectResult(t, next, current)
				var action struct {
					Scene    string   `json:"scene"`
					NextArgs []string `json:"next_args"`
				}
				requireOK(t, json.Unmarshal(next.body, &action))
				if i := slices.Index(action.NextArgs, "check"); action.Scene != take.Scene ||
					i < 0 || i+1 >= len(action.NextArgs) || action.NextArgs[i+1] != tc.selector {
					t.Errorf("next must offer check %s for %s, got %s", tc.selector, take.Scene, next.body)
				}
				checked := offline.reopen(t, t.TempDir(), offline.now, action.NextArgs...)
				assertRecordingReport(t, current, tc.first, checked, currentRecording("performance", take))
				followQualifiedCheckReview(t, offline, current, take, checked)
			})

			if tc.first == "program" {
				t.Run("program preview and audit", func(t *testing.T) {
					checked := offline.run(t, offline.now, "check", "program")
					assertProjectResult(t, checked, current)
					var preview programManifest
					requireOK(t, json.Unmarshal(checked.body, &preview))
					if preview.Digest == "" || len(preview.Chapters) != 2 ||
						preview.Chapters[0].Scene != take.Scene || preview.Chapters[1].Scene != "scene:"+tc.second {
						t.Fatalf("bare check program must preview both chapters, got %s", checked.body)
					}
					rendered := offline.run(t, offline.now, "render", "program")
					assertProjectResult(t, rendered, current)
					var render programRender
					requireOK(t, json.Unmarshal(rendered.body, &render))
					if render.Digest != preview.Digest || !reflect.DeepEqual(render.Manifest, preview) {
						t.Errorf("program preview does not match the rendered manifest: preview %+v, render %+v", preview, render.Manifest)
					}
					audited := offline.run(t, offline.now, "check", "program", "--audit")
					assertProjectResult(t, audited, current)
					audit := readDeliveryAudit(t, current, audited)
					if audit.Master.Status != "verified" || audit.Master.Digest != preview.Digest || len(audit.Chapters) != 2 {
						t.Errorf("check program --audit must verify the rendered master and both chapters, got %s", audited.body)
					}
				})
			}
		})
	}
}

func Test_CUE_246_CheckHelpExplainsSceneRecordingsAndProgramPreview(t *testing.T) {
	t.Chdir(t.TempDir())
	help := runRecordingCommand(t, "help", "check")
	assertEquivalentWorkflowResults(t, help, runRecordingCommand(t, "check", "--help"))
	var entry struct {
		Description json.RawMessage `json:"description"`
	}
	requireOK(t, json.Unmarshal(help.body, &entry))
	assertWorkflowGuidance(t, help.body, `(?i)\bscene:(?:id|program)\b`)
	assertWorkflowGuidance(t, entry.Description, `(?i)\b(?:recordings?|takes?)\b`)
	assertWorkflowGuidance(t, entry.Description, `(?i)\bcheck\s+program\b[^.\n]*\bpreview\b|\bpreview\b[^.\n]*\bcheck\s+program\b`)
}

func followQualifiedCheckReview(t *testing.T, offline playbackFixture, current projectIdentity, take recordingView, check commandResult) {
	t.Helper()
	var action struct {
		NextArgs []string `json:"next_args"`
	}
	requireOK(t, json.Unmarshal(check.body, &action))
	if len(action.NextArgs) == 0 {
		t.Fatalf("successful check did not offer a review action for %s: %s", take.Ref, check.body)
	}
	page := readReviewPage(t, current, take, offline.run(t, offline.now, action.NextArgs...))
	if page.Page != 1 || page.StartFrame != 0 {
		t.Errorf("first check must open review from the start of %s, got page %d at frame %d", take.Ref, page.Page, page.StartFrame)
	}
}
