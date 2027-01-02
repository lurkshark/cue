package project

import (
	"errors"
	"fmt"
	"math/big"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"
)

var (
	dialogueHeader = regexp.MustCompile(`^@([a-zA-Z0-9_-]+)(?:[ \t]+#([a-zA-Z0-9_-]+))?(?:[ \t]+at[ \t]+(-?[0-9]+)ms)?(?:[ \t]+\((.*)\))?$`)
	soundHeader    = regexp.MustCompile(`^\[(effect|ambience|music)[ \t]+("(?:[^"\\]|\\.)*"|[^\s\]#]+)(?:[ \t]+#([a-zA-Z0-9_-]+))?(?:[ \t]+(-?[0-9]+)ms)?(?:[ \t]+at[ \t]+(-?[0-9]+)ms)?\](?:[ \t](.*))?$`)
	pauseHeader    = regexp.MustCompile(`^\[pause[ \t]+(-?[0-9]+)ms(?:[ \t]+#([a-zA-Z0-9_-]+))?(?:[ \t]+at[ \t]+(-?[0-9]+)ms)?\]$`)
	sceneHeader    = regexp.MustCompile(`^\[scene[ \t]+([a-zA-Z0-9_-]+)\](?:[ \t](.*))?$`)
)

type screenplayCue struct {
	Cue
	direction string
	line      int
}

type screenplayScene struct {
	id, title string
	line      int
	cues      []screenplayCue
}

type screenplayProblem struct {
	line int
	err  error
}

type ScreenplayError struct {
	lines    []string
	problems []screenplayProblem
}

func (e *ScreenplayError) Error() string {
	var message strings.Builder
	for i, problem := range e.problems {
		if i != 0 {
			message.WriteByte('\n')
		}
		fmt.Fprintf(&message, "line %d: %s (%v)", problem.line+1, e.lines[problem.line], problem.err)
	}
	return message.String()
}

func (e *ScreenplayError) add(line int, err error) {
	e.problems = append(e.problems, screenplayProblem{line, err})
}

func (e *ScreenplayError) err() error {
	if len(e.problems) == 0 {
		return nil
	}
	slices.SortStableFunc(e.problems, func(a, b screenplayProblem) int { return a.line - b.line })
	return e
}

func isScreenplayDirective(line string) bool {
	return strings.HasPrefix(line, "@") || strings.HasPrefix(line, "[")
}

// Quoting keeps multiline values and literal directive-looking lines reversible.
func screenplayValue(text string) (string, error) {
	if strings.HasPrefix(text, `\"`) {
		return strconv.Unquote(text[1:])
	}
	return text, nil
}

func formatScreenplayValue(text string, singleLine bool) string {
	quote := text != strings.TrimSpace(text) || strings.HasPrefix(text, `\"`) ||
		strings.ContainsAny(text, "\r\x00") || singleLine && strings.ContainsRune(text, '\n')
	for _, line := range strings.Split(text, "\n") {
		quote = quote || isScreenplayDirective(strings.TrimSpace(line))
	}
	if quote {
		return "\\" + strconv.Quote(text)
	}
	return text
}

func screenplaySoundDescription(description string) string {
	if description != "" && description == strings.TrimSpace(description) &&
		!strings.ContainsAny(description, "\r\n") && !strings.ContainsAny(description[len(description)-1:], ".!?") &&
		!strings.HasSuffix(description, "…") {
		return description + "."
	}
	return description
}

func (s Scene) ScriptText() string {
	var text strings.Builder
	delivery := s.deliveries()
	for i, cue := range s.Cues {
		if i > 0 {
			text.WriteString("\n\n")
		}
		switch cue.Kind {
		case "dialogue":
			fmt.Fprintf(&text, "@%s #%s", cue.Voice, cue.ID)
		case "pause":
			fmt.Fprintf(&text, "[pause %dms #%s", cue.DurationMS, cue.ID)
		case "sfx", "ambience", "music":
			kind := cue.Kind
			if kind == "sfx" {
				kind = "effect"
			}
			name := cue.Sound
			if strings.ContainsAny(name, " \t\n\r]#\"") {
				name = strconv.Quote(name)
			}
			fmt.Fprintf(&text, "[%s %s #%s %dms", kind, name, cue.ID, cue.DurationMS)
		}
		if cue.StartMS != nil {
			fmt.Fprintf(&text, " at %dms", *cue.StartMS)
		}
		if cue.Kind == "dialogue" {
			if direction := delivery[cue.ID]; direction != "" {
				fmt.Fprintf(&text, " (%s)", formatScreenplayValue(direction, true))
			}
			fmt.Fprintf(&text, "\n%s", formatScreenplayValue(cue.Text, false))
			continue
		}
		text.WriteByte(']')
		if cue.Kind != "pause" {
			fmt.Fprintf(&text, " %s", formatScreenplayValue(screenplaySoundDescription(cue.Description), true))
		}
	}
	return text.String()
}

func parseScreenplay(text string, projectScope bool, check func() error) ([]screenplayScene, *ScreenplayError, error) {
	lines := strings.Split(text, "\n")
	problems := &ScreenplayError{lines: lines}
	var scenes []screenplayScene
	if !projectScope {
		scenes = append(scenes, screenplayScene{})
	}
	seenScenes := make(map[string]bool)
	for i := 0; i < len(lines); i++ {
		if err := check(); err != nil {
			return nil, nil, err
		}
		line := strings.TrimSpace(lines[i])
		if line == "" {
			continue
		}
		if header := sceneHeader.FindStringSubmatch(line); header != nil {
			id, title := header[1], header[2]
			if !projectScope || !catalogID.MatchString(id) || seenScenes[id] || strings.TrimSpace(title) == "" {
				problems.add(i, errors.New("expected a unique scene ID and title in a project script"))
				continue
			}
			seenScenes[id] = true
			scenes = append(scenes, screenplayScene{id: id, title: title, line: i})
			continue
		}
		if len(scenes) == 0 {
			problems.add(i, errors.New("start the script with a scene header"))
			continue
		}
		index := i
		var cue screenplayCue
		var err error
		if header := dialogueHeader.FindStringSubmatch(line); header != nil {
			next := i + 1
			for next < len(lines) && !isScreenplayDirective(strings.TrimSpace(lines[next])) {
				if err := check(); err != nil {
					return nil, nil, err
				}
				next++
			}
			body := strings.TrimSpace(strings.Join(lines[i+1:next], "\n"))
			cue.Kind, cue.Voice, cue.ID = "dialogue", header[1], header[2]
			cue.Text, err = screenplayValue(strings.ReplaceAll(body, "\r\n", "\n"))
			if err == nil {
				cue.StartMS, err = parseScreenplayStart(header[3])
			}
			if err == nil {
				cue.direction, err = screenplayValue(header[4])
			}
			i = next - 1
		} else {
			cue, err = parseSoundLine(line)
		}
		if err != nil {
			problems.add(index, err)
			continue
		}
		cue.line = index
		scenes[len(scenes)-1].cues = append(scenes[len(scenes)-1].cues, cue)
	}
	return scenes, problems, nil
}

func parseSoundLine(line string) (screenplayCue, error) {
	var cue screenplayCue
	var duration, at string
	if m := pauseHeader.FindStringSubmatch(line); m != nil {
		cue.Kind, cue.Description, duration, cue.ID, at = "pause", "Pause", m[1], m[2], m[3]
	} else if m := soundHeader.FindStringSubmatch(line); m != nil {
		cue.Kind, cue.Sound, cue.ID, duration, at = m[1], m[2], m[3], m[4], m[5]
		if cue.Kind == "effect" {
			cue.Kind = "sfx"
			if duration == "" {
				duration = "1000"
			}
		}
		var err error
		if strings.HasPrefix(cue.Sound, `"`) {
			cue.Sound, err = strconv.Unquote(cue.Sound)
			if err != nil {
				return cue, err
			}
		}
		cue.Description, err = screenplayValue(m[6])
		if err != nil {
			return cue, err
		}
	} else {
		return cue, errors.New("expected a dialogue, effect, ambience, music or pause cue")
	}
	length, err := strconv.ParseInt(duration, 10, 64)
	if err != nil || length <= 0 {
		return cue, errors.New("duration must be a positive integer in milliseconds")
	}
	cue.DurationMS = length
	cue.StartMS, err = parseScreenplayStart(at)
	return cue, err
}

func parseScreenplayStart(at string) (*int64, error) {
	if at == "" {
		return nil, nil
	}
	start, err := strconv.ParseInt(at, 10, 64)
	if err != nil || start < 0 {
		return nil, errors.New("start must be a nonnegative integer in milliseconds")
	}
	return &start, nil
}

func (r *ChangeRun) SetScreenplay(id, text string, projectScope bool, check func() error, reserve func(int64) (func(), error)) error {
	if !projectScope && strings.HasPrefix(text, textExportPrefix) {
		base, err := r.Scene(id, true, true)
		if err != nil {
			return err
		}
		working, err := r.work.editableScene(id)
		if err != nil {
			return err
		}
		baseText := base.ScriptText()
		text, err = r.checkTextExport(text, scriptPrefix+id, base.Revision, working.ScriptText() != baseText)
		if err != nil || text == baseText {
			return err
		}
	}
	if !utf8.ValidString(text) {
		return sceneProblem(ErrInvalidScene, id, "supply UTF-8 script text")
	}
	scenes, problems, err := parseScreenplay(text, projectScope, check)
	if err != nil {
		return err
	}
	work := r.work.snapshot()
	var defaultRef, defaultRevision string
	defaultSelected := false
	for _, part := range scenes {
		if err := check(); err != nil {
			return err
		}
		if projectScope {
			id = part.id
		}
		scene, err := work.editableScene(id)
		added := projectScope && errors.Is(err, ErrSceneMissing)
		if err != nil && !added {
			if !projectScope {
				return err
			}
			problems.add(part.line, err)
			continue
		}
		if added {
			if !defaultSelected {
				defaultRef, defaultRevision, err = r.onlySource()
				if err != nil {
					return err
				}
				defaultSelected = true
			}
			scene = InspectionScene{
				Scene: Scene{
					SceneSummary: SceneSummary{Ref: ScenePrefix + id, Source: defaultRef, Draft: true},
					SceneScript:  SceneScript{SourceRevision: defaultRevision},
				},
				Revision: work.Revision,
			}
		}
		if projectScope {
			scene.Title = part.title
		}
		previous := make(map[string]Cue, len(scene.Cues))
		for _, cue := range scene.Cues {
			previous[cue.ID] = cue
		}
		scene.Cues, scene.Turns = nil, nil
		seen := make(map[string]bool, len(part.cues))
		directions := make(map[string]string)
		var last *big.Int
		one := big.NewInt(1)
		for _, cue := range part.cues {
			if err := check(); err != nil {
				return err
			}
			if cue.ID == "" {
				if last == nil {
					last, err = r.screenplayCueNumber(work, id, part.cues)
					if err != nil {
						return err
					}
				}
				last.Add(last, one)
				digits := last.String()
				if _, err := reserve(int64(2*len(digits) + len(numberedCuePrefix))); err != nil {
					return err
				}
				cue.ID = numberedCuePrefix + digits
			}
			if seen[cue.ID] {
				problems.add(cue.line, sceneProblem(ErrInvalidScene, cue.ID, "duplicate cue ID"))
				continue
			}
			seen[cue.ID] = true
			if old, ok := previous[cue.ID]; ok && old.Kind == cue.Kind && cue.Description == screenplaySoundDescription(old.Description) {
				cue.Description = old.Description
			}
			if err := work.validateAuthoringCue(cue.Cue, cue.direction); err != nil {
				problems.add(cue.line, err)
				continue
			}
			scene.Cues = append(scene.Cues, cue.Cue)
			directions[cue.ID] = cue.direction
		}
		scene.rebuildTurns(directions)
		if added {
			err = work.addAuthoringScene(id, scene, "")
		} else {
			err = work.stageAuthoringScene(id, scene, true)
		}
		if err != nil {
			line := part.line
			var problem *SceneProblem
			if errors.As(err, &problem) {
				for _, cue := range part.cues {
					if cue.ID == problem.Subject {
						line = cue.line
						break
					}
				}
			}
			if len(problems.lines) == 1 && problems.lines[0] == "" {
				return err
			}
			problems.add(line, err)
		}
	}
	if err := problems.err(); err != nil {
		return err
	}
	r.work = work
	return nil
}

func (r *ChangeRun) onlySource() (string, string, error) {
	var ref string
	count := 0
	err := r.SourceRefs(false, true, func(candidate string) error {
		ref = candidate
		count++
		return nil
	})
	if err != nil || count != 1 {
		return "", "", err
	}
	revision, err := r.SourceRevision(ref, false)
	return ref, revision, err
}
