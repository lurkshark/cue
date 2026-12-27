package evals_test

import (
	"path/filepath"
	"strings"
	"testing"
)

const (
	temporaryValueLimit = 112 << 10
	roomForCopies       = 320 << 10
)

func Test_CUE_244_EvalCountsIntermediateCopies(t *testing.T) {
	root := filepath.Join(t.TempDir(), "production")
	initProject(t, root)
	limited, now := newHostedBoundary(t, map[string]int{"memory_bytes": temporaryValueLimit})
	roomy, _ := newHostedBoundary(t, map[string]int{"memory_bytes": roomForCopies})
	for _, tc := range []struct {
		name, source, fits, copies string
	}{
		{"list", `([10, 20] * 2560)`, `[1:3] == [20, 10]`, `[:][1:3] == [20, 10]`},
		{"tuple", `((10, 20, 30) * 1536)`, `[:3] == (10, 20, 30)`, `[::-1][:3] == (30, 20, 10)`},
		{"text", `("cue " * 22528)`, `[:4] == "cue "`, `[::-2][:4] == " u u"`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fits, _ := limited(t, now, "", "--project", root, "eval", tc.source+tc.fits)
			assertHostedValue(t, fits.body, true)
			copies, _ := roomy(t, now, "", "--project", root, "eval", tc.source+tc.copies)
			assertHostedValue(t, copies.body, true)
			over, _ := limited(t, now, "", "--project", root, "eval", tc.source+tc.copies)
			assertScriptMemoryLimit(t, over)
		})
	}
}

func Test_CUE_244_ComprehensionCopyFailureRollsBackApply(t *testing.T) {
	root, base, scene := workingProject(t)
	const script = workingLineEdit + `report(project.scene("01").line("answer").text)
values = [10, 20] * 2560
report([values[:][index] for index in range(3)])
`
	limited, now := newHostedBoundary(t, map[string]int{"memory_bytes": temporaryValueLimit})
	roomy, _ := newHostedBoundary(t, map[string]int{"memory_bytes": roomForCopies})
	scope := []string{"--project", root}
	fits, _ := limited(t, now, strings.Replace(script, "values[:]", "values[:3]", 1), append(scope, "run", "-")...)
	assertLedgerSuccess(t, fits, base)
	reports := workingPreviewReports(t, fits, 2)
	assertHostedValue(t, reports[0], workingLine)
	assertHostedValue(t, reports[1], []int{10, 20, 10})

	before := snapshotTree(t, root)
	args := append(scope, workingApplyArgs("copy-budget", workingReason, "-")...)
	over, _ := limited(t, now, script, args...)
	if over.status == 0 {
		t.Fatal("over-budget apply succeeded")
	}
	assertScriptMemoryLimit(t, over)
	assertNoHostedReports(t, over)
	assertBookDocument(t, base, "scene:01", scene, scope...)
	assertTree(t, root, before)

	applied, _ := roomy(t, now, script, args...)
	readWorkingCommit(t, applied, base, workingReason, true)
	scene.Cues[1].Text = workingLine
	assertBookDocument(t, applied.projectIdentity, "scene:01", scene, scope...)
}

func Test_CUE_244_ReleasedCopiesLeaveRoomForTheNextCopy(t *testing.T) {
	root := filepath.Join(t.TempDir(), "production")
	base := initProject(t, root)
	call, now := newHostedBoundary(t, map[string]int{"memory_bytes": roomForCopies})
	const script = `values = [10, 20] * 2560
text = "cue " * 22528
total = 0
for index in range(12):
    copy = values[:]
    copy[0] = index
    total += copy[0]
    copy = None
    excerpt = text[::-2]
    total += len(excerpt)
    excerpt = None
report([total, values[0], text[:4]])
`
	result, _ := call(t, now, script, "--project", root, "run", "-")
	assertLedgerSuccess(t, result, base)
	assertHostedValue(t, workingPreviewReports(t, result, 1)[0], []any{66 + 12*45056, 10, "cue "})
}

func Test_CUE_244_SliceSemanticsUnderTheMemoryLimit(t *testing.T) {
	root := filepath.Join(t.TempDir(), "production")
	base := initProject(t, root)
	call, now := newHostedBoundary(t, map[string]int{"memory_bytes": temporaryValueLimit})
	views, _ := call(t, now, "", "--project", root, "eval", `(
len(("cue " * 22528)[1:-1]) == 90110 and
len(((10, 20) * 2560)[1:-1]) == 5118 and
len(range(90112)[::2]) == 45056)`)
	assertHostedValue(t, views.body, true)

	const script = `order = []
def mark(label, value):
    order.append(label)
    return value
result = mark("input", [1, 2, 3, 4])[mark("start", None):mark("end", -5):mark("step", -2)]
report([order, result])
`
	result, _ := call(t, now, script, "--project", root, "run", "-")
	assertLedgerSuccess(t, result, base)
	assertHostedValue(t, workingPreviewReports(t, result, 1)[0], []any{[]string{"input", "start", "end", "step"}, []int{4, 2}})

	invalid, _ := call(t, now, "", "--project", root, "eval", `([10, 20] * 2560)[::0]`)
	assertInterviewRejection(t, invalid)
	if invalid.status == 0 || invalid.Error.Code != "SCRIPT_FAILED" {
		t.Errorf("expected a script error for the invalid slice step, got status %d and %.500s", invalid.status, invalid.body)
	}
}
