package evals_test

import (
	"errors"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/lurkshark/cue/packages/requests"
)

func Test_REQ_001_FindEveryWholeTerm(t *testing.T) {
	tests := []struct {
		name, term string
		lines      []string
		want       []requests.Use
	}{
		{
			name: "Unicode word", term: "Élan",
			lines: []string{
				"Élan, Élan! Élan",
				"PréÉlan Élanβ Élans Élan’s Élan_2 Élan\u0301",
				"«Élan»",
			},
			want: []requests.Use{
				{Line: 0, Span: requests.Span{Start: 0, End: 5}},
				{Line: 0, Span: requests.Span{Start: 7, End: 12}},
				{Line: 0, Span: requests.Span{Start: 14, End: 19}},
				{Line: 2, Span: requests.Span{Start: 2, End: 7}},
			},
		},
		{
			name: "phrase", term: "Port Élan",
			lines: []string{
				"Port Élan",
				"AirPort Élan Port Élans Port Élanier port Élan",
				"At (Port Élan), then Port Élan.",
			},
			want: []requests.Use{
				{Line: 0, Span: requests.Span{Start: 0, End: 10}},
				{Line: 2, Span: requests.Span{Start: 4, End: 14}},
				{Line: 2, Span: requests.Span{Start: 22, End: 32}},
			},
		},
		{
			name: "overlapping occurrences", term: "Bay Bay",
			lines: []string{"Bay Bay Bay"},
			want: []requests.Use{
				{Line: 0, Span: requests.Span{Start: 0, End: 7}},
				{Line: 0, Span: requests.Span{Start: 4, End: 11}},
			},
		},
		{
			name: "no matches", term: "Port Élan",
			lines: []string{"Port", "Élan", "Port Élans", "PORT ÉLAN"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := requests.FindUses(tt.lines, tt.term); !slices.Equal(got, tt.want) {
				t.Fatalf("uses of %q = %+v, want %+v", tt.term, got, tt.want)
			}
		})
	}
}

func Test_REQ_002_ReadingsMatchExactlyInOnePass(t *testing.T) {
	entries := []requests.Reading{
		{Term: "Arc", Reading: "Ark"},
		{Term: "New", Reading: "Fresh"},
		{Term: "Arc Harbor", Reading: "Dock district"},
		{Term: "New Arc", Reading: "Arc"},
		{Term: "US", Reading: "you ess"},
	}
	const script = "«New Arc Harbor»,  Arc! new Arc; Arc Harbor. ARC, Arcs? US us. Zürich."
	const want = "«Arc Harbor»,  Ark! new Ark; Dock district. ARC, Arcs? you ess us. Zürich."
	for _, order := range [][]requests.Reading{entries, reversed(entries)} {
		got, err := requests.CompileReadings(order).Render(script, "")
		if err != nil {
			t.Fatal(err)
		}
		if got.Spoken != want {
			t.Errorf("spoken = %q, want %q", got.Spoken, want)
		}
	}
}

func reversed(entries []requests.Reading) []requests.Reading {
	reversed := slices.Clone(entries)
	slices.Reverse(reversed)
	return reversed
}

func Test_REQ_003_ActingTagsStayWithTheirWords(t *testing.T) {
	readings := requests.CompileReadings([]requests.Reading{{Term: "Arc Bay", Reading: "Ark Bey"}})
	const script = "Arc Bay, turn at Arc Bay."
	const direction = "[whispers] Arc Bay[urgent], turn [brightly] at Arc Bay. [softly]"
	got, err := readings.Render(script, direction)
	if err != nil {
		t.Fatal(err)
	}
	want := requests.RenderedLine{
		Spoken:   "Ark Bey, turn at Ark Bey.",
		Directed: "[whispers] Ark Bey[urgent], turn [brightly] at Ark Bey. [softly]",
	}
	if got != want {
		t.Errorf("rendered = %+v, want %+v", got, want)
	}

	got, err = readings.Render(script, "Watch the horizon")
	if err != nil {
		t.Fatal(err)
	}
	want = requests.RenderedLine{Spoken: want.Spoken, Directed: want.Spoken, Instruction: "Watch the horizon"}
	if got != want {
		t.Errorf("plain instruction = %+v, want %+v", got, want)
	}
}

func Test_REQ_003_ActingTagInsideTermBlocksReading(t *testing.T) {
	readings := requests.CompileReadings([]requests.Reading{
		{Term: "Arc", Reading: "Ark"},
		{Term: "Arc Bay", Reading: "Ark Bey"},
	})
	for _, direction := range []string{"Arc [whispers] Bay, Arc.", "Arc[whispers] Bay, Arc."} {
		_, err := readings.Render("Arc Bay, Arc.", direction)
		var blocked *requests.BlockedReadingError
		if !errors.As(err, &blocked) {
			t.Errorf("direction %q: got %v, want blocked reading error", direction, err)
			continue
		}
		if !slices.Equal(blocked.Terms, []string{"Arc Bay"}) || !strings.Contains(err.Error(), "Arc Bay") {
			t.Errorf("direction %q: error %q names %q, want Arc Bay", direction, err, blocked.Terms)
		}
	}
}

func Test_REQ_004_CaseVariantsListDistinctSpellingsAndLines(t *testing.T) {
	lines := []string{
		"éLAN bAY! éLAN bAY; Élan Bay.",
		"ÉLAN BAY and éLAN bAY.",
		"PrééLAN bAY or ÉLAN BAYS; Élan BAY.",
		"éLAN bAY ÉLAN BAY.",
		"Élan-Bay, Élan Bays, Elan Bay.",
	}
	want := []requests.CaseVariant{
		{Spelling: "éLAN bAY", Lines: []int{0, 1, 3}, Count: 4},
		{Spelling: "ÉLAN BAY", Lines: []int{1, 3}, Count: 2},
		{Spelling: "Élan BAY", Lines: []int{2}, Count: 1},
	}
	if got := requests.OtherSpellings(lines, "Élan Bay"); !reflect.DeepEqual(got, want) {
		t.Errorf("case variants = %+v, want %+v", got, want)
	}
}

func Test_REQ_005_ExcerptIncludesSelectedUseWithinWordLimit(t *testing.T) {
	var readings requests.Readings
	const text = "Before Arc Bay, sail toward the island. After Arc Bay, turn home."
	const term = "Arc Bay"
	use := requests.Span{Start: strings.LastIndex(text, term)}
	use.End = use.Start + len(term)
	excerpt, err := readings.Excerpt(text, term, &use, 4)
	if err != nil {
		t.Fatal(err)
	}
	// The range of acceptable context avoids requiring either side to win ties.
	words := strings.FieldsFunc(excerpt, func(r rune) bool { return r == ' ' || r == ',' || r == '.' })
	if len(words) < 3 || len(words) > 4 {
		t.Errorf("excerpt %q has %d words, want 3 or 4", excerpt, len(words))
	}
	start := strings.Index(text, excerpt)
	if start < 0 || start > use.Start || start+len(excerpt) < use.End {
		t.Errorf("excerpt %q does not contain the selected use at byte %d", excerpt, use.Start)
	}
	textWords := strings.FieldsFunc(text, func(r rune) bool { return r == ' ' || r == ',' || r == '.' })
	if !containsWordSequence(textWords, words) {
		t.Errorf("excerpt %q does not contain whole neighboring words", excerpt)
	}

	const atStart = "Arc Bay, beyond the headland."
	excerpt, err = readings.Excerpt(atStart, term, nil, 2)
	if err != nil || strings.TrimRight(excerpt, ", ") != term {
		t.Errorf("excerpt at start = %q, %v, want the two-word term", excerpt, err)
	}
	if _, err := readings.Excerpt(atStart, term, nil, 1); err == nil {
		t.Error("excerpt succeeded with a limit too small for the term")
	}
}

func containsWordSequence(line, excerpt []string) bool {
	for i := 0; i+len(excerpt) <= len(line); i++ {
		if slices.Equal(line[i:i+len(excerpt)], excerpt) {
			return true
		}
	}
	return false
}

func Test_REQ_005_AmbiguousExcerptListsUses(t *testing.T) {
	var readings requests.Readings
	const text = "Élan checks in, then Élan calls Élanier."
	_, err := readings.Excerpt(text, "Élan", nil, 3)
	var ambiguous *requests.AmbiguousUseError
	if !errors.As(err, &ambiguous) {
		t.Fatalf("got %v, want ambiguous use error", err)
	}
	want := []requests.Span{{Start: 0, End: 5}, {Start: 22, End: 27}}
	if ambiguous.Term != "Élan" || !slices.Equal(ambiguous.Uses, want) {
		t.Errorf("ambiguity for %q lists %+v, want uses of Élan at %+v", ambiguous.Term, ambiguous.Uses, want)
	}
}
