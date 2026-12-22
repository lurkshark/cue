package entry

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"path/filepath"
	"strings"
	"unicode/utf8"

	"github.com/lurkshark/cue/packages/cue/internal/media"
	"github.com/lurkshark/cue/packages/cue/internal/project"
)

const (
	checkLinesUsage   = "cue check --lines PLAN"
	prepareLinesUsage = "cue check --lines --source FILE"
	renderLinesUsage  = "cue render --lines PLAN --out FILE"
)

type linePlan struct {
	Draft bool       `json:"draft"`
	Lines []lineSpec `json:"lines"`
}

type lineSpec struct {
	Speaker     string  `json:"speaker"`
	Text        string  `json:"text"`
	Take        string  `json:"take"`
	TrimHeadMS  int64   `json:"trim_head_ms"`
	TrimTailMS  int64   `json:"trim_tail_ms"`
	GapMS       int64   `json:"gap_ms"`
	CrossfadeMS int64   `json:"crossfade_ms"`
	GainDB      float64 `json:"gain_db"`
}

type lineReceipt struct {
	Draft      bool             `json:"draft"`
	SampleRate int              `json:"sample_rate"`
	DurationMS int64            `json:"duration_ms"`
	Peak       float64          `json:"peak"`
	Lines      []media.LineSpan `json:"lines"`
	Path       string           `json:"path,omitempty"`
}

type missingLineTake struct {
	Line int    `json:"line"`
	Take string `json:"take"`
}

func lineAssembly(command string, args []string) (any, *commandError) {
	pathArg := func(value string) bool { return value != "" && !strings.HasPrefix(value, "--") }
	var path, out string
	switch {
	case command == "check" && len(args) == 2 && args[0] == "--source" && pathArg(args[1]):
		return prepareLinePlan(args[1])
	case command == "check" && len(args) == 1 && pathArg(args[0]):
		path = args[0]
	case command == "render" && len(args) == 3 && args[1] == "--out" && pathArg(args[0]) && pathArg(args[2]):
		path, out = args[0], args[2]
	default:
		return nil, &commandError{Code: "USAGE", Message: "Supply a line plan path or a prose source for preparation.", Hint: "Run cue help " + command + " for line assembly usage."}
	}

	plan, err := loadLinePlan(path)
	if err != nil {
		return nil, invalidLinePlan(path, err)
	}
	takes, missing, diagnostic := readLineTakes(path, plan)
	if len(missing) > 0 {
		diagnostic = &commandError{Code: "LINE_TAKES_MISSING", Subject: path, Message: "Some lines have missing or empty takes.",
			Hint: "Supply a nonempty WAV or MP3 for each listed line and retry the check."}
		return struct {
			Draft   bool              `json:"draft"`
			Missing []missingLineTake `json:"missing"`
			Error   *commandError     `json:"error"`
		}{plan.Draft, missing, diagnostic}, diagnostic
	}
	if diagnostic != nil {
		return nil, diagnostic
	}

	mix := media.LineMix{}
	receipt := lineReceipt{Draft: plan.Draft, SampleRate: media.LineMixRate, Lines: make([]media.LineSpan, 0, len(takes))}
	for i, take := range takes {
		line := plan.Lines[i]
		span, err := mix.Append(take, line.GapMS, line.CrossfadeMS, line.GainDB)
		if err != nil {
			return nil, invalidLinePlan(path, fmt.Errorf("line %d: %w", i+1, err))
		}
		receipt.Lines = append(receipt.Lines, span)
	}
	receipt.DurationMS = mix.DurationMS()
	if out == "" {
		levels, _ := mix.Render(nil)
		receipt.Peak = levels.Peak
		return receipt, nil
	}
	if plan.Draft {
		return nil, &commandError{Code: "LINE_PLAN_DRAFT", Subject: path, Message: "The line plan is marked as a draft.",
			Hint: "Finish editing the line text and set draft to false before rendering."}
	}
	err = project.WriteAudioExport(out, func(w io.Writer) error {
		levels, err := mix.Render(w)
		receipt.Peak = levels.Peak
		return err
	})
	if errors.Is(err, media.ErrLineOverload) {
		return nil, &commandError{Code: "MIX_OVERLOAD", Subject: path, Message: err.Error(),
			Hint: "Reduce gain_db on loud or overlapping lines and check the peak again before rendering."}
	}
	if err != nil {
		return nil, exportReelError(out, err)
	}
	receipt.Path = out
	return receipt, nil
}

func invalidLinePlan(path string, err error) *commandError {
	return &commandError{Code: "INVALID_LINE_PLAN", Subject: path, Message: err.Error(),
		Hint: "Supply a readable UTF-8 JSON line plan with valid fields, trims, and joins. Run cue help check for the plan format."}
}

func loadLinePlan(path string) (linePlan, error) {
	var plan linePlan
	body, err := readLineDocument(path)
	if err != nil {
		return plan, err
	}
	var lines []json.RawMessage
	dec := json.NewDecoder(bytes.NewReader(body))
	seen, err := decodeObjectFields(dec, map[string]any{"draft": &plan.Draft, "lines": &lines})
	if err != nil {
		return plan, err
	}
	if _, err := dec.Token(); err != io.EOF || !seen["draft"] || len(lines) == 0 {
		return plan, errors.New("expected one JSON object with a boolean draft and a nonempty lines array")
	}
	for i, raw := range lines {
		var line lineSpec
		_, err := decodeObjectFields(json.NewDecoder(bytes.NewReader(raw)), map[string]any{
			"speaker": &line.Speaker, "text": &line.Text, "take": &line.Take, "trim_head_ms": &line.TrimHeadMS,
			"trim_tail_ms": &line.TrimTailMS, "gap_ms": &line.GapMS, "crossfade_ms": &line.CrossfadeMS, "gain_db": &line.GainDB,
		})
		if err != nil {
			return plan, fmt.Errorf("line %d: %w", i+1, err)
		}
		if strings.TrimSpace(line.Speaker) == "" || strings.TrimSpace(line.Text) == "" || strings.ContainsRune(line.Take, 0) {
			return plan, fmt.Errorf("line %d needs a nonblank speaker and text and a valid take path", i+1)
		}
		if min(line.TrimHeadMS, line.TrimTailMS, line.GapMS, line.CrossfadeMS) < 0 {
			return plan, fmt.Errorf("line %d: trims, gap_ms, and crossfade_ms must be nonnegative", i+1)
		}
		if line.CrossfadeMS > 0 && (line.GapMS > 0 || i == 0) {
			return plan, fmt.Errorf("line %d: crossfade requires a previous line and zero gap_ms", i+1)
		}
		plan.Lines = append(plan.Lines, line)
	}
	return plan, nil
}

func readLineTakes(path string, plan linePlan) ([]media.LineTake, []missingLineTake, *commandError) {
	takes := make([]media.LineTake, len(plan.Lines))
	var missing []missingLineTake
	var diagnostic *commandError
	for i, line := range plan.Lines {
		if strings.TrimSpace(line.Take) == "" {
			missing = append(missing, missingLineTake{i + 1, line.Take})
			continue
		}
		takePath := line.Take
		if !filepath.IsAbs(takePath) {
			takePath = filepath.Join(filepath.Dir(path), takePath)
		}
		take, err := media.ReadLineTake(takePath, line.TrimHeadMS, line.TrimTailMS)
		switch {
		case err == nil:
			takes[i] = take
		case errors.Is(err, fs.ErrNotExist), errors.Is(err, media.ErrEmptyLineTake):
			missing = append(missing, missingLineTake{i + 1, line.Take})
		case diagnostic == nil && errors.Is(err, media.ErrLineTrim):
			diagnostic = invalidLinePlan(path, fmt.Errorf("line %d: %w", i+1, err))
		case diagnostic == nil:
			diagnostic = audioError(takePath, err)
			diagnostic.Message = fmt.Sprintf("Line %d: %s", i+1, diagnostic.Message)
		}
	}
	return takes, missing, diagnostic
}

func prepareLinePlan(path string) (any, *commandError) {
	body, err := readLineDocument(path)
	if err != nil || strings.TrimSpace(string(body)) == "" || bytes.ContainsRune(body, 0) {
		if err == nil {
			err = errors.New("expected nonblank prose without NUL bytes")
		}
		return nil, &commandError{Code: "INVALID_LINE_PLAN", Subject: path, Message: err.Error(),
			Hint: "Supply a readable UTF-8 prose file with at least one nonempty paragraph."}
	}
	plan := linePlan{Draft: true}
	var paragraph []string
	addParagraph := func() {
		if len(paragraph) != 0 {
			plan.Lines = append(plan.Lines, lineSpec{Speaker: "Narrator", Text: strings.Join(paragraph, " "),
				Take: fmt.Sprintf("takes/line-%03d.wav", len(plan.Lines)+1)})
			paragraph = paragraph[:0]
		}
	}
	for text := range strings.SplitSeq(string(body), "\n") {
		if text = strings.TrimSpace(text); text == "" {
			addParagraph()
		} else {
			paragraph = append(paragraph, text)
		}
	}
	addParagraph()
	return plan, nil
}

func readLineDocument(path string) ([]byte, error) {
	file, err := media.OpenAudio(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	body, err := io.ReadAll(file)
	if err == nil && !utf8.Valid(body) {
		err = errors.New("expected valid UTF-8")
	}
	return body, err
}
