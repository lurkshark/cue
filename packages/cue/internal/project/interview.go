package project

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"
)

const (
	policyField = "editorial_policy"
	delegated   = "delegated"
)

var ErrInvalidAnswers = errors.New("invalid interview answers")

type Question struct {
	Field    string `json:"field"`
	Question string `json:"question"`
}

type interviewField struct{ key, label, question string }

var interviewFields = []interviewField{
	{"title", "Working title", "What working title should the audio adaptation have?"},
	{"audience", "Audience", "Who should listen to this adaptation?"},
	{"treatment", "Treatment", "What should the adaptation preserve or change from the story?"},
	{"narrator", "Narrator", "Who should narrate the story, and how should they sound?"},
	{"sound", "Sound", "What music, ambience, and sound effects should shape the adaptation?"},
	{"strategy", "Strategy", "Should the adaptation record each scene as one performance or record dialogue, effects, and ambience separately?"},
}

var briefFields = interviewFields[:len(interviewFields)-1]

type Interview struct {
	attestedPolicy string
	Answers        map[string]string `json:"answers"`
	PriorPolicy    string            `json:"prior_policy,omitempty"`
	Reason         string            `json:"reason,omitempty"`
}

type EditorialPolicy struct {
	Policy      string `json:"policy"`
	Authority   string `json:"authority"`
	PriorPolicy string `json:"prior_policy,omitempty"`
	Reason      string `json:"reason,omitempty"`
}

func (i Interview) Policy() EditorialPolicy {
	mode := i.attestedPolicy
	if mode == "" {
		mode = i.Answers[policyField]
	}
	var authority string
	switch mode {
	case "consultative":
		authority = "The producer chooses the remedy."
	case "autonomous":
		authority = "The agent may choose remedies within the brief. Spending must stay within a separate, existing grant."
	default:
		mode = delegated
		authority = "The agent may choose reversible local corrections. Consult the producer on significant creative changes or additional spending."
	}
	return EditorialPolicy{mode, authority, i.PriorPolicy, i.Reason}
}

func (i Interview) Remaining(source string) []Question {
	remaining := []Question{}
	for _, field := range interviewFields {
		if _, answered := i.Answers[field.key]; answered {
			continue
		}
		remaining = append(remaining, field.prompt(source))
	}
	return remaining
}

func (field interviewField) prompt(source string) Question {
	question := field.question
	if field.key == "title" && source != "" {
		question = fmt.Sprintf("What working title should the audio adaptation of %s have?", source)
	}
	return Question{Field: field.key, Question: question}
}

type Answer struct {
	Field, Value string
}

func (i Interview) validate(tx *catalogTx, answers []Answer, reason string) error {
	seen := make(map[string]bool, len(answers))
	var problems []string
	for _, answer := range answers {
		key, value := answer.Field, answer.Value
		if seen[key] {
			problems = append(problems, fmt.Sprintf("duplicate field %q", key))
		}
		seen[key] = true
		switch key {
		case policyField:
			switch value {
			case delegated, "consultative", "autonomous":
				if value != i.Policy().Policy && (strings.TrimSpace(reason) == "" || !utf8.ValidString(reason)) {
					problems = append(problems, "changing editorial_policy requires a producer rationale via --reason")
				}
			default:
				problems = append(problems, "editorial_policy must be delegated, consultative, or autonomous")
			}
		case "strategy":
			if _, err := tx.strategy(value); err != nil {
				return err
			}
		default:
			known := false
			for _, field := range interviewFields {
				known = known || field.key == key
			}
			if !known {
				problems = append(problems, fmt.Sprintf("unknown field %q", key))
			}
		}
		if strings.TrimSpace(value) == "" || !utf8.ValidString(value) {
			problems = append(problems, fmt.Sprintf("%q requires a nonblank UTF-8 answer", key))
		}
	}
	if len(problems) != 0 {
		return fmt.Errorf("%w: %s", ErrInvalidAnswers, strings.Join(problems, "; "))
	}
	return nil
}

func (p *Project) Answer(answers []Answer, reason string) (Production, error) {
	tx, err := p.beginCatalog(catalogWrite)
	if err != nil {
		return Production{}, err
	}
	if tx == nil {
		// Check an empty project before opening SQLite in create mode.
		if err := (Interview{}).validate(nil, answers, reason); err != nil {
			return Production{}, err
		}
		tx, err = p.beginCatalog(catalogCreate)
		if err != nil {
			return Production{}, err
		}
	}
	defer tx.close()
	state, err := tx.production(p.initial)
	if err != nil {
		return Production{}, err
	}
	i := &state.Interview
	if err := i.validate(tx, answers, reason); err != nil {
		return Production{}, err
	}

	current := i.Policy().Policy
	changed := false
	for _, answer := range answers {
		if i.Answers[answer.Field] == answer.Value {
			continue
		}
		i.Answers[answer.Field] = answer.Value
		if answer.Field == policyField && answer.Value != current {
			i.PriorPolicy, i.Reason = current, reason
		}
		changed = true
	}
	if !changed {
		return state, nil
	}
	data, err := json.Marshal(i)
	if err != nil {
		return Production{}, err
	}
	if err := tx.ensureSchema(); err != nil {
		return Production{}, err
	}
	body := string(data)
	if err := tx.recordRevision(&state.Identity, &body); err != nil {
		return Production{}, err
	}
	if i.Policy().Policy != current {
		if err := tx.reopenSelectedIssues(); err != nil {
			return Production{}, err
		}
		if i.Policy().Policy == "consultative" {
			if err := tx.endOrderGrants(); err != nil {
				return Production{}, err
			}
		}
	}
	return state, tx.Commit()
}

func (c *catalogTx) interview() (Interview, error) {
	i := Interview{Answers: map[string]string{}}
	if c == nil {
		return i, nil
	}
	if c.hasDecisions {
		err := c.QueryRow(`SELECT action FROM review_decisions WHERE target = ? ORDER BY position DESC LIMIT 1`, policyTarget).Scan(&i.attestedPolicy)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return i, err
		}
	}
	if !c.versioned {
		return i, nil
	}
	var body string
	err := c.QueryRow(`SELECT interview FROM content_revisions WHERE interview IS NOT NULL
		ORDER BY position DESC LIMIT 1`).Scan(&body)
	if errors.Is(err, sql.ErrNoRows) {
		return i, nil
	}
	if err != nil {
		return Interview{}, err
	}
	err = json.Unmarshal([]byte(body), &i)
	return i, err
}
