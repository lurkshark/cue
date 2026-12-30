package evals_test

import (
	"encoding/json"
	"fmt"
	"reflect"
	"strings"
	"testing"
)

func seedVersionScene(t *testing.T, layout string) *wireSceneFixture {
	f := newWireScene(t, layout+"-scene@1")
	f.permit(t, "pilot", 2*reelRate, 3000)
	f.permit(t, "dispatcher", 2*reelRate, 2000)
	f.save(t)
	return f
}

func supplierBody(t *testing.T, wire wireExportJob, supplier string) map[string]any {
	t.Helper()
	var body map[string]any
	requireOK(t, json.Unmarshal(wire.Body, &body))
	if wire.Via != "openrouter" || !reflect.DeepEqual(body["provider"], map[string]any{"only": []any{supplier}}) {
		t.Errorf("%s provider = %v, want %s", wire.Job, body["provider"], supplier)
	}
	delete(body, "provider")
	return body
}

func Test_CUE_270_CurrentSupplier(t *testing.T) {
	for _, layout := range []string{"integrated", "layered"} {
		t.Run(layout, func(t *testing.T) {
			f := seedVersionScene(t, layout)
			jobs := []string{"performance"}
			if layout == "layered" {
				jobs = append(jobs, "room", "bell")
			}
			old := f.export(t, "01", jobs...)
			f.current = applyStrategy(t, f.current, layout+"-scene@2")
			for i, row := range f.export(t, "01", jobs...) {
				before, after := "bytedance", "seed"
				if layout == "layered" && i == 0 {
					before, after = "fish-audio", "fish-audio"
				}
				if !reflect.DeepEqual(supplierBody(t, old[i], before), supplierBody(t, row, after)) {
					t.Errorf("unexpected provider or content for %s", row.Job)
				}
			}
		})
	}
}
func Test_CUE_270_Fallback(t *testing.T) {
	f := seedVersionScene(t, "layered")
	d := layeredStrategyFixture()
	d.SFX, d.Ambience = nil, nil
	f.current = importStrategy(t, f.current, "dry@1", d)
	f.current = applyStrategy(t, f.current, "dry@1")
	draft := sceneDocument{Title: "Reading", Source: f.doc.Source, Draft: true, Cues: []sceneCue{{ID: "opening", Kind: "dialogue", Text: castingLine}}}
	f.current = writeBookScene(t, f.current, "02", draft)
	for job, args := range map[string][]string{"audition": {"cast", "02", "opening", castingDirection}, "test-line": {"test-line", "01", "opening"}} {
		q := (&castingFixture{quoteHost: f.host, current: f.current}).inspectQuote(t, f.call(t, args...), false)
		w := f.export(t, q.Quote, job)[0]
		supplierBody(t, w, "seed")
	}
}
func Test_CUE_271_CustomSupplier(t *testing.T) {
	_, current, _ := sceneBookProject(t, "integrated-scene@1")
	d := integratedStrategyFixture()
	for _, supplier := range []string{"bytedance", "seed"} {
		d.Performance.Supplier = supplier
		current = importStrategy(t, current, supplier+"@1", d)
		if got := showStrategy(t, supplier+"@1"); got.Performance != d.Performance {
			t.Error(got)
		}
	}
	d.Performance.Via, d.Performance.Model = "fal", strategyFalModel
	assertPlaybackFailure(t, runStrategyCommand(t, "", "import", "strategy", writeStrategyFile(t, t.TempDir(), d), "--id", "bad@1"), "INVALID_STRATEGY")
}
func Test_CUE_272_PinnedRecordings(t *testing.T) {
	for _, layout := range []string{"integrated", "layered"} {
		t.Run(layout, func(t *testing.T) {
			f := seedVersionScene(t, layout)
			call := func(args ...string) commandResult { return f.call(t, args...) }
			requests := exportReuseRequests(t, f.current, "01")
			for job, request := range requests {
				take, _ := importReuseTake(t, &f.current, "01", job, "keep-"+job, 2700)
				f.current = requireReuseReceipt(t, f.current, take, receiptForRequest(t, request, take))
				assertLedgerSuccess(t, call(heardReviewArgs(take.Ref, take.Digest, "Heard take.", 0, take.DurationMS)...), f.current)
				approveTarget(t, f.current, call, take.Ref)
			}
			before := readPlannedRequestDigests(t, f.current, call("plan", "01"))
			for _, version := range []string{"1", "2"} {
				if version == "2" {
					f.current = applyStrategy(t, f.current, layout+"-scene@2")
				}
				quote := readSceneQuote(t, f.current, call("estimate", "01"))
				if len(quote.Jobs) != len(requests) {
					t.Fatal("job count changed")
				}
				for _, row := range quote.Jobs {
					changed := version == "2" && (layout == "integrated" || row.Job != "performance")
					if (row.RequestDigest != before[row.Job]) != changed || (row.Action == "reuse") == changed {
						t.Errorf("wrong impact for %s v%s: %+v", row.Job, version, row)
					}
					state := "approved"
					if changed {
						state = "stale"
					}
					readApproval(t, f.current, call("status", "01"), "take:keep-"+row.Job, state)
					assertHostedValue(t, evalHosted(t, fmt.Sprintf(`project.scene("01").take(%q).id`, row.Job)), "keep-"+row.Job)
				}
			}
		})
	}
}
func Test_CUE_273_LegacyGuidance(t *testing.T) {
	for _, layout := range []string{"integrated", "layered"} {
		t.Run(layout, func(t *testing.T) {
			f := seedVersionScene(t, layout)
			check := func(s string) {
				if !strings.Contains(s, "OpenRouter") || !strings.Contains(s, "bytedance") || !strings.Contains(s, layout+"-scene@2") || !strings.Contains(s, "no longer") {
					t.Errorf("missing supplier warning: %q", s)
				}
			}
			check(showStrategy(t, layout+"-scene@1").Limitations)
			for _, custom := range []bool{false, true} {
				if custom {
					d := integratedStrategyFixture()
					if layout == "layered" {
						d = layeredStrategyFixture()
					}
					f.current = importStrategy(t, f.current, "custom@1", d)
					f.current = applyStrategy(t, f.current, "custom@1")
				}
				for _, row := range readSceneQuote(t, f.current, f.call(t, "estimate", "01")).Jobs {
					if row.Model == strategySeedModel {
						check(row.Guidance)
						if row.Quote == "" {
							t.Error("lost quote")
						}
					}
				}
			}
		})
	}
}

func checkSeedAdvice(t *testing.T, source, guidance, layout string) {
	t.Helper()
	if layout == "" {
		if strings.Contains(guidance, "bytedance") || strings.Contains(guidance, "-scene@2") {
			t.Errorf("%s warned for a current supplier: %q", source, guidance)
		}
		return
	}
	other := "layered"
	if layout == "layered" {
		other = "integrated"
	}
	for _, want := range []string{"OpenRouter", "no longer accept", "bytedance", "new orders", layout + "-scene@2"} {
		if !strings.Contains(guidance, want) {
			t.Errorf("%s missing %q in supplier guidance: %q", source, want, guidance)
		}
	}
	if strings.Contains(guidance, other+"-scene@2") {
		t.Errorf("%s suggests changing layout: %q", source, guidance)
	}
}

func checkSampleAdvice(t *testing.T, f *wireSceneFixture, layout string) {
	t.Helper()
	cast := &castingFixture{quoteHost: f.host, current: f.current}
	for source, sample := range map[string]castingQuote{
		"cast":             cast.quote(t, "opening", castingDirection),
		"production.quote": cast.hostQuote(t, "None", "opening", castingDirection),
		"test-line":        cast.inspectQuote(t, f.call(t, "test-line", "01", "opening"), false),
	} {
		checkSeedAdvice(t, source, sample.Guidance, layout)
		shown := readQuoteInspection(t, f.current, f.call(t, "show", sample.Quote))
		checkSeedAdvice(t, "show "+source, shown.Guidance, layout)
	}
}

func Test_CUE_307_SampleSeedWarning(t *testing.T) {
	for _, layout := range []string{"layered", "integrated"} {
		t.Run(layout, func(t *testing.T) {
			checkSampleAdvice(t, seedVersionScene(t, layout), layout)
		})
	}
}

func Test_CUE_308_SeedAdviceFollowsLayout(t *testing.T) {
	for _, custom := range []strategyDefinition{layeredStrategyFixture(), integratedStrategyFixture()} {
		t.Run(custom.Layout, func(t *testing.T) {
			layout := custom.Layout
			f := seedVersionScene(t, layout)
			checkSeedAdvice(t, "strategy", showStrategy(t, layout+"-scene@1").Limitations, layout)
			f.current = importStrategy(t, f.current, "custom@1", custom)
			for _, id := range []string{"custom@1", layout + "-scene@2", layout + "-fal@1"} {
				f.current = applyStrategy(t, f.current, id)
				want := ""
				if id == "custom@1" {
					want = layout
				}
				checkSampleAdvice(t, f, want)
				for _, job := range readSceneQuote(t, f.current, f.call(t, "estimate", "01")).Jobs {
					if job.Model == strategySeedModel || job.Model == strategyFalModel {
						checkSeedAdvice(t, id+" estimate "+job.Job, job.Guidance, want)
					}
				}
			}
		})
	}
}
