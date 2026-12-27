package evals_test

import (
	"fmt"
	"path/filepath"
	"testing"
)

func Test_CUE_248_SharedTextFitsMemoryBudget(t *testing.T) {
	root := filepath.Join(t.TempDir(), "production")
	base := initProject(t, root)
	limited, now := newHostedBoundary(t, map[string]int{"memory_bytes": 8 << 20})
	roomy, _ := newHostedBoundary(t, map[string]int{"memory_bytes": 16 << 20})
	args := []string{"--project", root, "run", "-"}

	for _, tc := range []struct {
		name, literalPrefix string
	}{
		{"string", ""},
		{"bytes", "b"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			pattern := tc.literalPrefix + `"Cue!"`
			empty := tc.literalPrefix + `""`
			suffix := tc.literalPrefix + `"?"`
			const size = 5_000_000
			setup := fmt.Sprintf("original = %s * %d\n", pattern, size/4)

			t.Run("unchanged value", func(t *testing.T) {
				script := setup + fmt.Sprintf("report(len(original) == %d and original[:4] == %s and original[-4:] == %s)\n", size, pattern, pattern)
				result, _ := limited(t, now, script, args...)
				assertLedgerSuccess(t, result, base)
				assertHostedValue(t, workingPreviewReports(t, result, 1)[0], true)
			})

			for _, op := range []struct {
				name, expression string
			}{
				{"empty on right", "original + " + empty},
				{"empty on left", empty + " + original"},
				{"one on right", "original * 1"},
				{"one on left", "1 * original"},
			} {
				t.Run(op.name, func(t *testing.T) {
					script := setup + "report((" + op.expression + ") == original)\n"
					result, _ := limited(t, now, script, args...)
					assertLedgerSuccess(t, result, base)
					assertHostedValue(t, workingPreviewReports(t, result, 1)[0], true)
				})
			}

			t.Run("nonempty suffix requires storage", func(t *testing.T) {
				script := setup + "result = original + " + suffix + "\n" +
					"report(result[:-1] == original and result[-1:] == " + suffix + ")\n"
				fits, _ := roomy(t, now, script, args...)
				assertLedgerSuccess(t, fits, base)
				assertHostedValue(t, workingPreviewReports(t, fits, 1)[0], true)
				over, _ := limited(t, now, script, args...)
				assertScriptMemoryLimit(t, over)
				assertNoHostedReports(t, over)
			})
		})
	}
}
