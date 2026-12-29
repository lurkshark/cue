package providers_test

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/lurkshark/cue/packages/providers"
)

const (
	openRouterSeed  = "bytedance-seed/seed-audio-1-5"
	openRouterDrama = "fish-audio/drama-3"
	falSeed         = "bytedance/seed-audio-1.5/text-to-audio"
)

func Test_PRV_001_OpenRouterBody(t *testing.T) {
	refs := exampleReferences()
	turns := []providers.Turn{
		{Voice: "lookout", Text: "Is that the ferry?"},
		{Voice: "pilot", Text: "Stay on the radio."},
		{Voice: "lookout", Text: "I have it in sight."},
	}
	t.Run("Seed", func(t *testing.T) {
		const prompt = "Say \"stand by\", then wait."
		request := providers.SpeechRequest{
			Provider: "openrouter", Model: openRouterSeed, Supplier: "bytedance", Prompt: prompt, References: refs,
		}
		body := buildBody(t, request, "")
		assertJSONFields(t, body, map[string]any{
			"model": openRouterSeed, "input": prompt, "response_format": "mp3",
			"provider": map[string]any{"only": []any{"bytedance"}},
			"input_references": []any{
				map[string]any{"type": "input_audio", "input_audio": map[string]any{"data": wavURI(refs[0].WAV)}},
				map[string]any{"type": "input_audio", "input_audio": map[string]any{"data": wavURI(refs[1].WAV)}},
			},
		})
	})
	t.Run("Drama", func(t *testing.T) {
		request := providers.SpeechRequest{
			Provider: "openrouter", Model: openRouterDrama, Supplier: "fish-audio", Turns: turns,
		}
		body := buildBody(t, request, "")
		assertJSONFields(t, body, map[string]any{
			"model": openRouterDrama, "response_format": "mp3", "provider": map[string]any{"only": []any{"fish-audio"}},
			"input": []any{
				map[string]any{"voice": "lookout", "text": "Is that the ferry?"},
				map[string]any{"voice": "pilot", "text": "Stay on the radio."},
				map[string]any{"voice": "lookout", "text": "I have it in sight."},
			},
		})
	})
}

func Test_PRV_002_FalBody(t *testing.T) {
	request := falSpeechRequest()
	request.References = exampleReferences()
	body := buildBody(t, request, falSeed)
	assertJSONFields(t, body, map[string]any{
		"prompt": request.Prompt, "output_format": "mp3",
		"audio_urls": []any{wavURI(request.References[0].WAV), wavURI(request.References[1].WAV)},
	})

	request.References = nil
	body = buildBody(t, request, falSeed)
	assertJSONFields(t, body, map[string]any{"prompt": request.Prompt, "output_format": "mp3"})
	if urls, present := body["audio_urls"]; present {
		t.Errorf("audio_urls present without references: %v", urls)
	}
}

func Test_PRV_003_FalReferenceLimits(t *testing.T) {
	const maxBytes = 15_000_000
	refs := make([]providers.Reference, 6)
	for i := range refs {
		refs[i] = providers.Reference{Name: fmt.Sprintf("voice-%d", i+1), WAV: []byte{byte(i)}, Duration: 2 * time.Second}
	}
	refs[5].WAV = make([]byte, maxBytes+1)
	refs[5].Duration = 30 * time.Second

	t.Run("inclusive limits", func(t *testing.T) {
		request := falSpeechRequest()
		request.References = append([]providers.Reference(nil), refs...)
		request.References[5].WAV = refs[5].WAV[:maxBytes]
		body, _, failure := providers.BuildSpeechRequest(request)
		if len(body) == 0 || failure != nil {
			t.Fatalf("six references at the size and duration limits yielded %d bytes, failure %+v", len(body), failure)
		}
	})

	for _, tc := range []struct {
		name     string
		rejected []providers.Reference
		subject  string
		position int
	}{
		{"too many", append(append([]providers.Reference(nil), refs[:5]...), refs[0], refs[1]), "", 0},
		{"too short", append(refs[:2:2], providers.Reference{Name: "short-take", WAV: []byte{1}, Duration: 2*time.Second - time.Millisecond}), "short-take", 3},
		{"too long", append(refs[:3:3], providers.Reference{Name: "long-take", WAV: []byte{2}, Duration: 30*time.Second + time.Millisecond}), "long-take", 4},
		{"too many bytes", refs, "voice-6", 6},
		{"first of two violations", []providers.Reference{{Name: "first"}, refs[5]}, "first", 1},
		{"unnamed", []providers.Reference{refs[0], {}}, "", 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			request := falSpeechRequest()
			request.References = tc.rejected
			body, _, failure := providers.BuildSpeechRequest(request)
			if len(body) != 0 || failure == nil || failure.Code == "" {
				t.Fatalf("invalid references yielded %d body bytes, failure %+v", len(body), failure)
			}
			assertReferencePosition(t, failure, tc.position)
			message := strings.ToLower(failure.Message)
			if tc.position == 0 {
				if !strings.Contains(message, "reference") || !containsAny(message, "six", "6", "too many") {
					t.Errorf("failure does not describe the reference count limit: %q", failure.Message)
				}
			} else if tc.subject == "" {
				if failure.Message != "the reference WAV must be 2–30 seconds for fal Seed" {
					t.Errorf("expected the problem alone, got %q", failure.Message)
				}
			} else if !strings.HasPrefix(failure.Message, fmt.Sprintf("Reference %q: ", tc.subject)) {
				t.Errorf("failure does not identify reference %q: %q", tc.subject, failure.Message)
			}
		})
	}
}

// Failure aliases a type in the implementation. Inspect the public field
// without requiring it to exist for the fail-first build.
func assertReferencePosition(t *testing.T, failure *providers.Failure, want int) {
	t.Helper()
	field := reflect.ValueOf(*failure).FieldByName("ReferencePosition")
	if !field.IsValid() || !field.CanInterface() {
		t.Fatal("Failure must expose ReferencePosition")
	}
	if got, ok := field.Interface().(int); !ok || got != want {
		t.Errorf("ReferencePosition = %v (%s), want int %d", field.Interface(), field.Type(), want)
	}
}

func Test_PRV_004_SupportedRoutes(t *testing.T) {
	if providers.OpenRouterSeedModel != openRouterSeed || providers.OpenRouterDramaModel != openRouterDrama || providers.FalSeedModel != falSeed {
		t.Fatal("exported model IDs differ from the supported wire IDs")
	}
	for _, provider := range []string{"openrouter", "fal", "other", ""} {
		t.Run(fmt.Sprintf("provider %q", provider), func(t *testing.T) {
			for _, model := range []string{openRouterSeed, openRouterDrama, falSeed, "unknown-model", ""} {
				for _, supplier := range []string{"bytedance", "seed", "fish-audio", "another-supplier", ""} {
					request := providers.SpeechRequest{Provider: provider, Model: model, Supplier: supplier}
					if model == openRouterDrama {
						request.Turns = []providers.Turn{{Voice: "pilot", Text: "Prepare to dock."}}
					} else {
						request.Prompt = "Prepare to dock."
					}
					body, _, failure := providers.BuildSpeechRequest(request)
					allowed := provider == "openrouter" && model == openRouterSeed && (supplier == "bytedance" || supplier == "seed") ||
						provider == "openrouter" && model == openRouterDrama && supplier == "fish-audio" ||
						provider == "fal" && model == falSeed && supplier == "bytedance"
					if allowed && (len(body) == 0 || failure != nil) {
						t.Errorf("supported route for model %q and supplier %q produced %d body bytes, failure %+v", model, supplier, len(body), failure)
					}
					if !allowed && (len(body) != 0 || failure == nil || failure.Code == "") {
						t.Errorf("unsupported route for model %q and supplier %q produced %d body bytes, failure %+v", model, supplier, len(body), failure)
					}
				}
			}
		})
	}
}

func falSpeechRequest() providers.SpeechRequest {
	return providers.SpeechRequest{Provider: "fal", Model: falSeed, Supplier: "bytedance", Prompt: "Confirm the harbor is clear."}
}

func exampleReferences() []providers.Reference {
	return []providers.Reference{
		{Name: "lookout", WAV: []byte{'R', 'I', 'F', 'F', 0xfb, 0x01}, Duration: 3 * time.Second},
		{Name: "pilot", WAV: []byte{'R', 'I', 'F', 'F', 0xff, 0x02, 0x03}, Duration: 4 * time.Second},
	}
}

func wavURI(wav []byte) string {
	return "data:audio/wav;base64," + base64.StdEncoding.EncodeToString(wav)
}

func buildBody(t *testing.T, request providers.SpeechRequest, wantPath string) map[string]any {
	t.Helper()
	data, path, failure := providers.BuildSpeechRequest(request)
	if failure != nil || path != wantPath {
		t.Fatalf("build returned path %q, failure %+v; want path %q and no failure", path, failure, wantPath)
	}
	var body map[string]any
	if err := json.Unmarshal(data, &body); err != nil {
		t.Fatalf("decode request JSON: %v", err)
	}
	return body
}

func assertJSONFields(t *testing.T, body, fields map[string]any) {
	t.Helper()
	for name, want := range fields {
		if got := body[name]; !reflect.DeepEqual(got, want) {
			t.Errorf("field %q = %#v; want %#v", name, got, want)
		}
	}
}

func containsAny(s string, alternatives ...string) bool {
	for _, alternative := range alternatives {
		if strings.Contains(s, alternative) {
			return true
		}
	}
	return false
}

func Test_PRV_017_SeedVoiceLimit(t *testing.T) {
	refs := append(exampleReferences(), exampleReferences()...)
	req := providers.SpeechRequest{Provider: "openrouter", Model: openRouterSeed, Supplier: "bytedance", References: refs[:3]}
	if got := buildBody(t, req, "")["input_references"].([]any); len(got) != 3 {
		t.Fatalf("references: %v", got)
	}
	req.References = refs
	body, _, failure := providers.BuildSpeechRequest(req)
	fal := falSpeechRequest()
	fal.References = append(refs, refs[:3]...)
	_, _, tooMany := providers.BuildSpeechRequest(fal)
	if len(body) != 0 || failure == nil || tooMany == nil || failure.Code != tooMany.Code || failure.ReferencePosition != 0 {
		t.Errorf("got %d bytes, failure %#v, fal %#v", len(body), failure, tooMany)
	}
}

func Test_PRV_018_ReferenceCapacity(t *testing.T) {
	for _, tc := range []struct {
		provider, model string
		want            int
	}{
		{"openrouter", openRouterSeed, 3}, {"fal", falSeed, 6}, {"openrouter", openRouterDrama, 0},
		{"other", falSeed, 0}, {"fal", openRouterSeed, 0}, {"openrouter", falSeed, 0}, {"openrouter", "missing", 0},
	} {
		if got := providers.MaxReferences(tc.provider, tc.model); got != tc.want {
			t.Errorf("%s/%s: got %d want %d", tc.provider, tc.model, got, tc.want)
		}
	}
}
