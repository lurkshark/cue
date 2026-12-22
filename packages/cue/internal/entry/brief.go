package entry

import (
	"crypto/rand"
	"errors"
	"fmt"
	"maps"
	"os"
	"strings"
	"unicode/utf8"
)

func (p *project) showBrief() map[string]any {
	return map[string]any{"project": p.ID, "revision": p.Revision, "brief": p.Brief}
}

func (p *project) briefComplete() bool {
	return p.Brief["approach"] != "" && p.Brief["audience"] != "" && p.Brief["strategy"] != ""
}

func validAnswer(name, value string) bool {
	switch name {
	case "approach", "audience", "sound":
		return strings.TrimSpace(value) != "" && utf8.ValidString(value)
	case "strategy":
		return value == "integrated" || value == "layered"
	default:
		return false
	}
}

func (p *project) updateBrief(args []string) (any, *diagnostic) {
	if p.Story == "" {
		return nil, &diagnostic{"NO_SOURCE", "Run cue import source PATH --id story first."}
	}
	invalid := &diagnostic{"INVALID_BRIEF", "Use cue brief with nonempty --approach, --audience, --sound or --strategy (integrated or layered) answers."}
	if len(args) == 0 || len(args)%2 != 0 {
		return nil, invalid
	}
	answers := make(map[string]string)
	for len(args) > 0 {
		name, ok := strings.CutPrefix(args[0], "--")
		if !ok || !validAnswer(name, args[1]) {
			return nil, invalid
		}
		if _, repeated := answers[name]; repeated {
			return nil, &diagnostic{"INVALID_BRIEF", "Provide only one value for --" + name + "."}
		}
		answers[name] = args[1]
		args = args[2:]
	}
	updated := *p
	updated.Brief = make(map[string]string)
	maps.Copy(updated.Brief, p.Brief)
	maps.Copy(updated.Brief, answers)
	if maps.Equal(p.Brief, updated.Brief) {
		return p.showBrief(), nil
	}
	updated.Issue = nil
	updated.Revision = rand.Text()
	if problem := p.save(updated); problem != nil {
		return nil, problem
	}
	return updated.showBrief(), nil
}

func (p *project) next() map[string]any {
	result := map[string]any{"project": p.ID, "revision": p.Revision}
	guide := func(stage, message string, args ...string) {
		result["stage"], result["guidance"] = stage, message
		if len(args) > 0 {
			result["next_args"] = args
		}
	}
	switch {
	case p.Story == "":
		guide("source", "Import the story. Replace PATH with the path to your UTF-8 text file.", "import", "source", "PATH", "--id", "story")
	case p.Brief["approach"] == "" && p.Brief["audience"] == "":
		guide("brief", "How should we adapt this story, and who is the intended audience? Read it with cue show source:story. Save either answer first or both together.", "brief", "--approach", "APPROACH", "--audience", "AUDIENCE")
	case p.Brief["approach"] == "":
		guide("brief", "How closely should the adaptation follow the story?", "brief", "--approach", "APPROACH")
	case p.Brief["audience"] == "":
		guide("brief", "Who is the intended audience?", "brief", "--audience", "AUDIENCE")
	case p.Brief["strategy"] == "":
		guide("strategy", "Choose integrated to preserve one performance with its sounds together, or layered to adjust dialogue, effects and ambience independently.", "brief", "--strategy", "STRATEGY")
	default:
		p.sceneGuidance(result)
	}
	p.decisionGuidance(result)
	return result
}

func (p *project) exportBrief(path string) (any, *diagnostic) {
	var doc strings.Builder
	fmt.Fprintf(&doc, "# Production brief\n\n- Project: %s\n- Revision: %s\n- Source: source:story\n", p.ID, p.Revision)
	for _, name := range []string{"Approach", "Audience", "Sound", "Strategy"} {
		if answer := p.Brief[strings.ToLower(name)]; answer != "" {
			fmt.Fprintf(&doc, "\n## %s\n\n%s\n", name, answer)
		}
	}
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if errors.Is(err, os.ErrExist) {
		return nil, &diagnostic{"OUTPUT_EXISTS", "Choose a new output filename."}
	}
	failed := &diagnostic{"EXPORT_FAILED", "Check write access and free space at the destination."}
	if err != nil {
		return nil, failed
	}
	_, err = f.WriteString(doc.String())
	if f.Close() != nil || err != nil {
		return nil, failed
	}
	return map[string]any{"project": p.ID, "revision": p.Revision, "path": path}, nil
}
