package evals_test

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

type deliveryWorkRange struct {
	Scene      string `json:"scene"`
	StartFrame int    `json:"start_frame"`
	EndFrame   int    `json:"end_frame"`
}

type deliveryCacheWork struct {
	Reused       []deliveryWorkRange `json:"reused_ranges"`
	Recomputed   []deliveryWorkRange `json:"recomputed_ranges"`
	SourceFrames *int64              `json:"dry_source_decoded_frames"`
}

func readDeliveryCacheWork(t *testing.T, result commandResult) deliveryCacheWork {
	t.Helper()
	got := successJSON[struct {
		Cache *deliveryCacheWork
	}](t, result)
	if got.Cache == nil || got.Cache.SourceFrames == nil {
		t.Fatalf("delivery must report reused and recomputed ranges and source decode work")
	}
	return *got.Cache
}

func assertDeliveryReuse(t *testing.T, result commandResult) {
	t.Helper()
	work := readDeliveryCacheWork(t, result)
	if *work.SourceFrames != 0 || len(work.Recomputed) != 0 || len(work.Reused) == 0 {
		t.Errorf("an unchanged delivery should reuse finished parts with zero source decode or recomputation, got %+v and %d decoded frames",
			work, *work.SourceFrames)
	}
}

func Test_CUE_552_ReuseAndSceneLocalInvalidation(t *testing.T) {
	for _, verb := range []string{"check", "render"} {
		t.Run(verb, func(t *testing.T) {
			root := programFixture(t, 4)
			for i := range 4 {
				programRecording(t, root, fmt.Sprintf("%02d", i+7), 700, stereoTone(1000, 600+200*i, 300+100*i))
			}
			takeForDelivery(t, root, "08", "middle-alternate", 700, 2300)
			commitIntake(t, root, programScript+`program.overlap("07", "08", ms=125)
program.overlap("08", "09", ms=175)`, "Overlap the middle scene with its neighbors")
			run := func() commandResult {
				t.Helper()
				return runLongDelivery(t, root, verb, "program").result
			}
			first := readDeliverySummary(t, run())
			warm := run()
			if got := readDeliverySummary(t, warm); !reflect.DeepEqual(got, first) {
				t.Errorf("warming the cache changed the delivery: %+v and %+v", first, got)
			}
			assertDeliveryReuse(t, warm)

			commitIntake(t, root, `project.scene("08").select_take("performance", project.take("middle-alternate"))`,
				"Choose a different reading with the same duration")
			changed := run()
			after := readDeliverySummary(t, changed)
			if after.Digest == first.Digest || after.Frames != first.Frames || len(after.Scenes) != 4 {
				t.Fatalf("the replacement should change only the sound, got %+v", after)
			}

			work := readDeliveryCacheWork(t, changed)
			middle := after.Scenes[1]
			if *work.SourceFrames <= 0 {
				t.Error("a newly selected original needs decoding")
			}
			if len(work.Recomputed) == 0 || len(work.Reused) == 0 {
				t.Fatalf("a changed scene should recompute some parts and reuse others, got %+v", work)
			}
			for _, part := range work.Recomputed {
				if part.StartFrame < middle.StartFrame || part.EndFrame > middle.EndFrame || part.StartFrame >= part.EndFrame {
					t.Errorf("recomputed range %+v is outside the changed scene and its overlaps [%d,%d)", part, middle.StartFrame, middle.EndFrame)
				}
			}
			for _, frame := range []int{middle.StartFrame + 48, (middle.StartFrame + middle.EndFrame) / 2, middle.EndFrame - 48} {
				found := false
				for _, part := range work.Recomputed {
					found = found || part.StartFrame <= frame && frame < part.EndFrame
				}
				if !found {
					t.Errorf("the changed scene or one of its two overlaps at frame %d was not recomputed: %+v", frame, work.Recomputed)
				}
			}
			assertDeliveryReuse(t, run())
		})
	}
}

func readDeliveryProjectFiles(root string) (map[string]bool, error) {
	files := make(map[string]bool)
	err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.Type().IsRegular() {
			files[path] = true
		}
		return nil
	})
	return files, err
}

func deliveryProjectFiles(t *testing.T, root string) map[string]bool {
	t.Helper()
	files, err := readDeliveryProjectFiles(root)
	requireOK(t, err)
	return files
}

func newDeliveryCacheFiles(t *testing.T, root string, before map[string]bool) []string {
	t.Helper()
	var files []string
	for path := range deliveryProjectFiles(t, root) {
		if !before[path] {
			files = append(files, path)
		}
	}
	if len(files) == 0 {
		t.Fatal("check should leave finished parts in the project for later commands")
	}
	return files
}

func Test_CUE_553_RecoverRemovedAndCorruptFinishedParts(t *testing.T) {
	for _, test := range []struct{ fault, recoverWith, repeatWith string }{
		{"same-length damage", "render", "check"},
		{"removed", "check", "render"},
	} {
		t.Run(test.fault, func(t *testing.T) {
			root := recordedProgram(t, 3)
			before := deliveryProjectFiles(t, root)
			baseline := readDeliverySummary(t, runLongDelivery(t, root, "check", "program").result)
			files := newDeliveryCacheFiles(t, root, before)
			damagedPCM := 0
			for _, path := range files {
				if test.fault == "removed" {
					requireOK(t, os.Remove(path))
					continue
				}
				info, err := os.Stat(path)
				requireOK(t, err)
				// Preserve the small indexes so decoding must be triggered by
				// verification of an audio payload, rather than invalid metadata.
				if info.Size() >= 4096 {
					damageDeliveryOriginals(t, []string{path}, false)
					damagedPCM++
				}
			}
			if test.fault != "removed" && damagedPCM == 0 {
				t.Fatal("fixture did not damage a finished audio payload")
			}
			recovered := runLongDelivery(t, root, test.recoverWith, "program").result
			if got := readDeliverySummary(t, recovered); !reflect.DeepEqual(got, baseline) {
				t.Errorf("%s cache changed the computed result: %+v and %+v", test.fault, baseline, got)
			}
			if got := readDeliveryCacheWork(t, recovered); len(got.Recomputed) == 0 {
				t.Errorf("parts affected by %s cache were not rebuilt", test.fault)
			}
			repeated := runLongDelivery(t, root, test.repeatWith, "program").result
			if got := readDeliverySummary(t, repeated); !reflect.DeepEqual(got, baseline) {
				t.Errorf("repeat after recovery disagreed with the original check: %+v and %+v", baseline, got)
			}
			assertDeliveryReuse(t, repeated)
		})
	}
}

func assertColdDeliveryDigest(t *testing.T, result commandResult, expected string) {
	t.Helper()
	got := successJSON[struct {
		Identical *bool
		Digest    string
	}](t, result)
	if got.Identical == nil || !*got.Identical || got.Digest != expected {
		t.Errorf("cold check must independently reproduce saved digest %s, got %s", expected, result.body)
	}
}

func Test_CUE_554_ColdRenderUsesItsOriginalRecordings(t *testing.T) {
	root := programFixture(t, 2)
	original := takeForDelivery(t, root, "07", "cold-first", 620, 1500)
	takeForDelivery(t, root, "07", "cold-replacement", 620, 2100)
	takeForDelivery(t, root, "08", "cold-second", 760, 1250)
	saved := runLongDelivery(t, root, "render", "program").result
	expected := readDeliverySummary(t, saved)
	ref := programRenderRef(t, saved)
	commitIntake(t, root, `project.scene("07").select_take("performance", project.take("cold-replacement"))`,
		"Replace the current opening after saving its render")
	if current := readDeliverySummary(t, runLongDelivery(t, root, "check", "program").result); current.Digest == expected.Digest {
		t.Fatal("fixture should have an audibly different current program")
	}

	cold := runLongDelivery(t, root, "check", ref, "--cold").result
	assertColdDeliveryDigest(t, cold, expected.Digest)
	work := readDeliveryCacheWork(t, cold)
	if *work.SourceFrames <= 0 || len(work.Reused) != 0 {
		t.Errorf("cold check should decode the original audio without reusing parts, got %+v and %d decoded frames", work, *work.SourceFrames)
	}

	damageDeliveryOriginals(t, original, true)
	missing := runLongDelivery(t, root, "check", ref, "--cold").result
	if missing.status == 0 {
		check := successJSON[struct{ Identical *bool }](t, missing)
		if check.Identical == nil || *check.Identical {
			t.Errorf("cold check claimed to reproduce a missing original: %s", missing.body)
		}
	}
	if !strings.Contains(string(missing.body), "take:cold-first") {
		t.Errorf("cold check should identify the unavailable historical original, got %s", missing.body)
	}
}
