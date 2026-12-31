package dialogue

type Reading struct {
	Term    string
	Reading string
}

type RenderedLine struct {
	Spoken      string
	Directed    string
	Instruction string
}

type Span struct {
	Start int
	End   int
}

type Use struct {
	Line int
	Span Span
}

type CaseVariant struct {
	Spelling string
	Lines    []int
	Count    int
}

type BlockedReadingError struct {
	Terms []string
}

func (*BlockedReadingError) Error() string { return "reading blocked by acting direction" }

type AmbiguousUseError struct {
	Term string
	Uses []Span
}

func (*AmbiguousUseError) Error() string { return "term has multiple uses" }

// Readings and the operations below are temporary implementations for evals.
type Readings struct{}

func CompileReadings([]Reading) Readings { return Readings{} }

func (Readings) Render(text, delivery string) (RenderedLine, error) {
	return RenderedLine{Spoken: text, Directed: text, Instruction: delivery}, nil
}

func FindUses([]string, string) []Use { return nil }

func OtherSpellings([]string, string) []CaseVariant { return nil }

func (Readings) Excerpt(string, string, *Span, int) (string, error) { return "", nil }
