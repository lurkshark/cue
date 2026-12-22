package entry

import (
	"crypto/rand"
	"crypto/sha256"
	"fmt"
	"os"
	"unicode/utf8"
)

func (p *project) receipt() map[string]any {
	return map[string]any{"project": p.ID, "revision": p.Revision,
		"ref": "source:story", "sha256": fmt.Sprintf("%x", sha256.Sum256([]byte(p.Story)))}
}

func (p *project) showStory() (any, *diagnostic) {
	if p.Story == "" {
		return nil, &diagnostic{"NO_SOURCE", "Run cue import source PATH --id story first."}
	}
	result := p.receipt()
	result["text"] = p.Story
	return result, nil
}

func (p *project) importStory(path string) (any, *diagnostic) {
	data, err := os.ReadFile(path)
	if err != nil || len(data) == 0 || !utf8.Valid(data) {
		return nil, &diagnostic{"INVALID_SOURCE", "Supply a readable, nonempty UTF-8 story file."}
	}
	if p.Story != "" {
		if p.Story == string(data) {
			return p.receipt(), nil
		}
		return nil, &diagnostic{"SOURCE_EXISTS", "Read the existing story with cue show source:story or start a separate production."}
	}
	updated := *p
	updated.Story = string(data)
	updated.Revision = rand.Text()
	if problem := p.save(updated); problem != nil {
		return nil, problem
	}
	return updated.receipt(), nil
}
