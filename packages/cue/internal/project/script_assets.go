package project

import (
	"database/sql"
	"errors"
	"maps"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"
)

type stagedSource struct {
	Ref  string `json:"ref"`
	Text string `json:"text"`
}

func (r *ChangeRun) AddSource(id, text string) (string, error) {
	if !catalogID.MatchString(id) {
		return "", sceneProblem(ErrSourceID, id, "use a letter or digit followed by letters, digits, underscores or hyphens")
	}
	if text == "" {
		return "", sceneProblem(ErrSourceEmpty, id, "supply nonempty text")
	}
	if !utf8.ValidString(text) {
		return "", sceneProblem(ErrSourceEncoding, id, "source text must be UTF-8")
	}

	ref := sourcePrefix + id
	// Compare existing bytes before staging. There is no change for an exact retry.
	existing, err := r.sourceText(ref, false, int64(len(text)))
	switch {
	case errors.Is(err, ErrSourceMissing):
		r.sources = append(r.sources, stagedSource{Ref: ref, Text: text})
	case errors.Is(err, ErrSourceSize), err == nil && existing != text:
		return "", sceneProblem(ErrSourceConflict, ref, "the existing source has different text")
	case err != nil:
		return "", err
	}
	return ref, nil
}

func (r *ChangeRun) SourceRef(id string, base bool) (string, error) {
	id = strings.TrimPrefix(id, sourcePrefix)
	ref := sourcePrefix + id
	if !base && slices.ContainsFunc(r.sources, func(source stagedSource) bool { return source.Ref == ref }) {
		return ref, nil
	}
	if !catalogID.MatchString(id) {
		return "", sceneProblem(ErrSourceMissing, ref, "use a source ID from project.sources")
	}
	if err := r.observe(ref); err != nil {
		return "", err
	}
	if r.reads[ref] == "" {
		return "", sceneProblem(ErrSourceMissing, ref, "use a source ID from project.sources")
	}
	return ref, nil
}

func (r *ChangeRun) SourceText(ref string, base bool, maxBytes int64) (string, error) {
	if _, err := r.SourceRef(ref, base); err != nil {
		return "", err
	}
	return r.sourceText(ref, base, maxBytes)
}

func (r *ChangeRun) sourceText(ref string, base bool, maxBytes int64) (string, error) {
	if !base {
		for _, source := range r.sources {
			if source.Ref == ref {
				if int64(len(source.Text)) > maxBytes {
					return "", ErrSourceSize
				}
				return source.Text, nil
			}
		}
	}
	var size int64
	var text []byte
	err := r.base.tx.QueryRow(`SELECT length(body), CASE WHEN length(body) <= ? THEN body END
		FROM sources WHERE id = ?`, maxBytes, strings.TrimPrefix(ref, sourcePrefix)).Scan(&size, &text)
	if errors.Is(err, sql.ErrNoRows) {
		return "", ErrSourceMissing
	}
	if err != nil {
		return "", err
	}
	if size > maxBytes {
		return "", ErrSourceSize
	}
	return string(text), nil
}

func (r *ChangeRun) SourceRefs(base, observe bool, add func(string) error) error {
	if observe {
		if err := r.observe("sources"); err != nil {
			return err
		}
	}
	rows, err := r.base.tx.Query(`SELECT id FROM sources ORDER BY position`)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return err
		}
		if err := add(sourcePrefix + id); err != nil {
			return err
		}
	}
	if err := rows.Err(); err != nil {
		return err
	}
	if !base {
		for _, source := range r.sources {
			if err := add(source.Ref); err != nil {
				return err
			}
		}
	}
	return nil
}

func (r *ChangeRun) AddProgram(name, text string, library bool) (RecipeSummary, error) {
	if !catalogID.MatchString(name) {
		return RecipeSummary{}, recipeProblem(ErrRecipeRef, name, "use a letter or digit followed by letters, digits, underscores or hyphens")
	}
	ref := RecipePrefix + name
	if library {
		ref = RecipeLibraryPrefix + name
	}
	header, err := ParseRecipeHeader(ref, text, library)
	if err != nil {
		return RecipeSummary{}, err
	}
	summary := RecipeSummary{Ref: ref, Description: header.Description}
	digest := RecipeDigest(text)
	var committed string
	err = r.base.tx.QueryRow(`SELECT digest FROM script_programs WHERE ref = ?`, ref).Scan(&committed)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return RecipeSummary{}, err
	}
	if committed == digest {
		delete(r.programs, ref)
	} else {
		r.programs[ref] = scriptProgram{RecipeSummary: summary, Text: text, Digest: digest}
	}
	return summary, nil
}

func (r *ChangeRun) Recipes(base bool, add func(RecipeSummary) error) error {
	if err := r.observe("recipes"); err != nil {
		return err
	}
	if base || len(r.programs) == 0 {
		return r.base.Recipes(add)
	}

	staged := slices.Sorted(maps.Keys(r.programs))
	staged = slices.DeleteFunc(staged, func(ref string) bool { return strings.HasPrefix(ref, RecipeLibraryPrefix) })
	err := r.base.Recipes(func(recipe RecipeSummary) error {
		for len(staged) != 0 && staged[0] < recipe.Ref {
			if err := add(r.programs[staged[0]].RecipeSummary); err != nil {
				return err
			}
			staged = staged[1:]
		}
		if len(staged) != 0 && staged[0] == recipe.Ref {
			recipe = r.programs[staged[0]].RecipeSummary
			staged = staged[1:]
		}
		return add(recipe)
	})
	if err != nil {
		return err
	}
	for _, ref := range staged {
		if err := add(r.programs[ref].RecipeSummary); err != nil {
			return err
		}
	}
	return nil
}

func (r *ChangeRun) ObserveRecipe(ref string) error { return r.observe(ref) }

func (r *ChangeRun) ReadProgram(ref string, maxBytes int64) (text, digest string, err error) {
	if err := r.observe(ref); err != nil {
		return "", "", err
	}
	return r.base.ReadProgram(ref, maxBytes)
}

func (r *ChangeRun) captureEdits() savedEdits {
	edits := r.work.savedEdits()
	edits.Sources = slices.Clone(r.sources)
	edits.Programs = maps.Clone(r.programs)
	return edits
}

func (e savedEdits) empty() bool {
	return !e.intakeChanged() && len(e.Sources) == 0 && len(e.Programs) == 0
}

func (e savedEdits) intakeChanged() bool {
	return e.Title != nil || len(e.BriefAnswers) != 0 || e.BriefText != nil ||
		e.Strategy != "" || len(e.Strategies) != 0
}

func (e savedEdits) equal(other savedEdits) bool {
	return pointerEqual(e.Title, other.Title) && pointerEqual(e.BriefText, other.BriefText) &&
		maps.Equal(e.BriefAnswers, other.BriefAnswers) && e.Strategy == other.Strategy &&
		slices.EqualFunc(e.Strategies, other.Strategies, func(a, b Strategy) bool { return a.equal(b) }) &&
		slices.Equal(e.Sources, other.Sources) && maps.Equal(e.Programs, other.Programs)
}

func pointerEqual(a, b *string) bool {
	return a == b || a != nil && b != nil && *a == *b
}

func (e savedEdits) refs() []string {
	var refs []string
	if e.Title != nil {
		refs = append(refs, "title")
	}
	if len(e.BriefAnswers) != 0 || e.BriefText != nil {
		refs = append(refs, briefRef)
	}
	if e.Strategy != "" {
		refs = append(refs, "strategy")
	}
	for _, strategy := range e.Strategies {
		refs = append(refs, strategy.Ref)
	}
	for _, source := range e.Sources {
		refs = append(refs, source.Ref)
	}
	return append(refs, slices.Sorted(maps.Keys(e.Programs))...)
}

func (e savedEdits) writeAssets(tx *catalogTx, revision string) error {
	for _, source := range e.Sources {
		id := strings.TrimPrefix(source.Ref, sourcePrefix)
		if _, err := tx.Exec(`INSERT INTO sources (id, revision, digest, body) VALUES (?, ?, ?, ?)`,
			id, revision, RecipeDigest(source.Text), []byte(source.Text)); err != nil {
			return err
		}
	}
	for _, ref := range slices.Sorted(maps.Keys(e.Programs)) {
		program := e.Programs[ref]
		if _, err := tx.Exec(`INSERT INTO script_programs (ref, revision, description, digest, body) VALUES (?, ?, ?, ?, ?)
			ON CONFLICT(ref) DO UPDATE SET revision = excluded.revision, description = excluded.description,
			digest = excluded.digest, body = excluded.body`, ref, revision, program.Description, program.Digest, []byte(program.Text)); err != nil {
			return err
		}
	}
	return nil
}

func (c *catalogTx) scriptAssetVersion(ref string) (string, error) {
	var version string
	var err error
	switch {
	case ref == "sources":
		var position int64
		err = c.QueryRow(`SELECT coalesce(max(position), 0) FROM sources`).Scan(&position)
		version = strconv.FormatInt(position, 10)
	case ref == "recipes":
		var count int64
		err = c.QueryRow(`SELECT count(*) FROM script_programs WHERE ref NOT GLOB '@project/lib/*'`).Scan(&count)
		version = strconv.FormatInt(count, 10)
	case strings.HasPrefix(ref, sourcePrefix):
		err = c.QueryRow(`SELECT revision FROM sources WHERE id = ?`, strings.TrimPrefix(ref, sourcePrefix)).Scan(&version)
	default:
		err = c.QueryRow(`SELECT revision FROM script_programs WHERE ref = ?`, ref).Scan(&version)
	}
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	return version, err
}
