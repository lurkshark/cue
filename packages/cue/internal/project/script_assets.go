package project

import (
	"database/sql"
	"errors"
	"maps"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"
)

type stagedSource struct {
	Ref      string `json:"ref"`
	Text     string `json:"text"`
	Revision string `json:"revision"`
	New      bool   `json:"new,omitempty"`
}

const sourceRevisionSchema = `CREATE TABLE IF NOT EXISTS source_revisions (
	position INTEGER PRIMARY KEY,
	source_id TEXT NOT NULL REFERENCES sources(id),
	revision TEXT NOT NULL,
	body BLOB NOT NULL,
	UNIQUE (source_id, revision)
) STRICT`

func validateSourceText(ref, text string) error {
	if text == "" {
		return sceneProblem(ErrSourceEmpty, ref, "supply nonempty text")
	}
	if !utf8.ValidString(text) {
		return sceneProblem(ErrSourceEncoding, ref, "source text must be UTF-8")
	}
	return nil
}

func (r *ChangeRun) AddSource(id, text string) (string, error) {
	if !catalogID.MatchString(id) {
		return "", sceneProblem(ErrSourceID, id, "use a letter or digit followed by letters, digits, underscores or hyphens")
	}
	ref := sourcePrefix + id
	if err := validateSourceText(ref, text); err != nil {
		return "", err
	}
	revision, err := r.SourceRevision(ref, false)
	switch {
	case errors.Is(err, ErrSourceMissing):
		r.stageSource(ref, text, true)
	case err != nil:
		return "", err
	default:
		existing, err := r.PinnedSourceText(ref, revision, int64(len(text)))
		if errors.Is(err, ErrSourceSize) || err == nil && existing != text {
			return "", sceneProblem(ErrSourceConflict, ref, "the existing source has different text")
		}
		if err != nil {
			return "", err
		}
	}
	return ref, nil
}

func (r *ChangeRun) stageSource(ref, text string, added bool) {
	source := stagedSource{Ref: ref, Text: text, Revision: newContentRevision(), New: added}
	r.sourceHistory[source.Revision] = source
	i := slices.IndexFunc(r.sources, func(s stagedSource) bool { return s.Ref == ref })
	if i < 0 {
		r.sources = append(r.sources, source)
	} else {
		r.sources[i] = source
	}
}

func (r *ChangeRun) SetSourceText(ref, text string) error {
	if err := validateSourceText(ref, text); err != nil {
		return err
	}
	revision, err := r.SourceRevision(ref, false)
	if err != nil {
		return err
	}
	current, err := r.PinnedSourceText(ref, revision, int64(len(text)))
	if err == nil && current == text {
		return nil
	}
	if err != nil && !errors.Is(err, ErrSourceSize) {
		return err
	}
	if committed := r.reads[ref]; committed != "" {
		original, err := r.PinnedSourceText(ref, committed, int64(len(text)))
		if err == nil && original == text {
			r.sources = slices.DeleteFunc(r.sources, func(source stagedSource) bool { return source.Ref == ref })
			return nil
		}
		if err != nil && !errors.Is(err, ErrSourceSize) {
			return err
		}
	}
	r.stageSource(ref, text, r.reads[ref] == "")
	return nil
}

func (r *ChangeRun) SourceRef(id string, base bool) (string, error) {
	ref := sourcePrefix + strings.TrimPrefix(id, sourcePrefix)
	_, err := r.SourceRevision(ref, base)
	return ref, err
}

func (r *ChangeRun) SourceRevision(ref string, base bool) (string, error) {
	if !base {
		for _, source := range r.sources {
			if source.Ref == ref {
				return source.Revision, nil
			}
		}
	}
	if !catalogID.MatchString(strings.TrimPrefix(ref, sourcePrefix)) {
		return "", sceneProblem(ErrSourceMissing, ref, "use a source ID from project.sources")
	}
	if err := r.observe(ref); err != nil {
		return "", err
	}
	if revision := r.reads[ref]; revision != "" {
		return revision, nil
	}
	return "", sceneProblem(ErrSourceMissing, ref, "use a source ID from project.sources")
}

func (r *ChangeRun) SourceText(ref string, base bool, maxBytes int64) (string, error) {
	revision, err := r.SourceRevision(ref, base)
	if err != nil {
		return "", err
	}
	return r.PinnedSourceText(ref, revision, maxBytes)
}

func (r *ChangeRun) PinnedSourceText(ref, revision string, maxBytes int64) (string, error) {
	if source, exists := r.sourceHistory[revision]; exists && source.Ref == ref {
		if int64(len(source.Text)) > maxBytes {
			return "", ErrSourceSize
		}
		return source.Text, nil
	}
	return r.base.tx.sourceRevisionText(ref, revision, maxBytes)
}

func (c *catalogTx) sourceRevisionText(ref, revision string, maxBytes int64) (string, error) {
	var size int64
	var text []byte
	id := strings.TrimPrefix(ref, sourcePrefix)
	query := `SELECT length(body), CASE WHEN length(body) <= ? THEN body END FROM sources WHERE id = ? AND revision = ?`
	err := c.QueryRow(query, maxBytes, id, revision).Scan(&size, &text)
	if errors.Is(err, sql.ErrNoRows) {
		query = `SELECT length(body), CASE WHEN length(body) <= ? THEN body END FROM source_revisions WHERE source_id = ? AND revision = ?`
		err = c.QueryRow(query, maxBytes, id, revision).Scan(&size, &text)
	}
	if errors.Is(err, sql.ErrNoRows) {
		return "", sceneProblem(ErrSourceMissing, ref, "no text for this source revision")
	}
	if err != nil {
		return "", err
	}
	if size > maxBytes {
		return "", ErrSourceSize
	}
	return string(text), nil
}

func (c *catalogTx) originalSourceRevision(ref string) (string, error) {
	var table bool
	if err := c.QueryRow(`SELECT EXISTS(SELECT 1 FROM sqlite_schema WHERE name = 'source_revisions')`).Scan(&table); err != nil {
		return "", err
	}
	if table {
		var revision string
		err := c.QueryRow(`SELECT revision FROM source_revisions WHERE source_id = ? ORDER BY position LIMIT 1`,
			strings.TrimPrefix(ref, sourcePrefix)).Scan(&revision)
		if !errors.Is(err, sql.ErrNoRows) {
			return revision, err
		}
	}
	return c.scriptAssetVersion(ref)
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
			if source.New {
				if err := add(source.Ref); err != nil {
					return err
				}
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
	edits.VoiceSamples = slices.Clone(r.voiceSamples)
	edits.VoiceGeneration = maps.Clone(r.voiceGeneration)
	edits.IssueChanges = slices.Clone(r.work.edits.issueChanges)
	edits.Sources = slices.Clone(r.sources)
	current := make(map[string]bool, len(r.sources))
	for _, source := range r.sources {
		current[source.Revision] = true
	}
	for _, id := range slices.Sorted(maps.Keys(edits.Scenes)) {
		revision := edits.Scenes[id].SourceRevision
		if source, staged := r.sourceHistory[revision]; staged && !current[revision] {
			edits.SourceHistory = append(edits.SourceHistory, source)
			current[revision] = true
		}
	}
	edits.Programs = maps.Clone(r.programs)
	return edits
}

func (e savedEdits) empty() bool {
	return len(e.Decisions)+len(e.IssueChanges)+len(e.Publications) == 0 && e.contentUnchanged()
}

func (e savedEdits) contentUnchanged() bool {
	return e.ProgramPlan == nil && e.SceneOrder == nil && len(e.Mixes) == 0 && !e.intakeChanged() && !e.authoringChanged() && len(e.Sources) == 0 && len(e.SourceHistory) == 0 && len(e.Programs) == 0 &&
		len(e.Readings) == 0 && len(e.GlossaryNotes) == 0 && len(e.Takes) == 0 && len(e.Sounds) == 0 && len(e.TakeSelections) == 0 &&
		len(e.TakeMarks)+len(e.TakeTranscripts)+len(e.PerformanceEdits)+len(e.VoiceSamples)+len(e.VoiceGeneration) == 0
}

func (e savedEdits) intakeChanged() bool {
	return e.Title != nil || len(e.BriefAnswers) != 0 || e.BriefText != nil ||
		e.Strategy != "" || len(e.Strategies) != 0
}

func (e savedEdits) equal(other savedEdits) bool {
	return slices.Equal(e.Publications, other.Publications) && reflect.DeepEqual(e.ProgramPlan, other.ProgramPlan) && slices.Equal(e.SceneOrder, other.SceneOrder) &&
		slices.EqualFunc(e.IssueChanges, other.IssueChanges, func(a, b issueChange) bool { return a.ID == b.ID && a.Version == b.Version }) && slices.EqualFunc(e.Decisions, other.Decisions, func(a, b DecisionPreview) bool {
		return a.Target == b.Target && a.Version == b.Version && a.Verdict == b.Verdict && a.Reason == b.Reason
	}) && maps.EqualFunc(e.Mixes, other.Mixes, func(a, b scriptMixRecord) bool {
		return a.sameSettings(b)
	}) && maps.EqualFunc(e.PerformanceEdits, other.PerformanceEdits, func(a, b savedPerformanceEdit) bool {
		return a.Take == b.Take && a.Digest == b.Digest && a.Frames == b.Frames
	}) && pointerEqual(e.Title, other.Title) && pointerEqual(e.BriefText, other.BriefText) &&
		maps.Equal(e.BriefAnswers, other.BriefAnswers) && e.Strategy == other.Strategy &&
		slices.EqualFunc(e.Strategies, other.Strategies, func(a, b Strategy) bool { return a.equal(b) }) &&
		slices.Equal(e.Sources, other.Sources) && slices.Equal(e.SourceHistory, other.SourceHistory) &&
		maps.Equal(e.Programs, other.Programs) && e.equalAuthoring(other) &&
		maps.EqualFunc(e.Readings, other.Readings, pointerEqual) && slices.Equal(e.GlossaryNotes, other.GlossaryNotes) &&
		slices.Equal(e.TakeMarks, other.TakeMarks) && slices.Equal(e.TakeTranscripts, other.TakeTranscripts) &&
		slices.Equal(e.Takes, other.Takes) && reflect.DeepEqual(e.ReusedRequests, other.ReusedRequests) &&
		slices.Equal(e.Sounds, other.Sounds) && slices.Equal(e.TakeSelections, other.TakeSelections) &&
		slices.Equal(e.VoiceSamples, other.VoiceSamples) && maps.Equal(e.VoiceGeneration, other.VoiceGeneration)
}

func pointerEqual(a, b *string) bool {
	return a == b || a != nil && b != nil && *a == *b
}

func (e savedEdits) refs() []string {
	var refs []string
	if e.ProgramPlan != nil {
		refs = append(refs, programDependency)
	}
	if e.SceneOrder != nil {
		refs = append(refs, "scenes")
	}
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
	for _, term := range slices.Sorted(maps.Keys(e.Readings)) {
		refs = append(refs, glossaryReadingPrefix+term)
	}
	for _, note := range e.GlossaryNotes {
		ref := glossaryNotePrefix + note.Voice + ":" + note.Term
		if !slices.Contains(refs, ref) {
			refs = append(refs, ref)
		}
	}
	for _, take := range e.Takes {
		refs = append(refs, take.Ref)
	}
	for _, sound := range e.Sounds {
		refs = append(refs, sound.Ref)
	}
	for _, selection := range e.TakeSelections {
		refs = append(refs, selectionRef(strings.TrimPrefix(selection.Scene, ScenePrefix), selection.Job))
	}
	for _, id := range slices.Sorted(maps.Keys(e.PerformanceEdits)) {
		refs = append(refs, EditPrefix+id)
	}
	for _, sample := range e.VoiceSamples {
		ref := voiceSamplePrefix + sample.Voice
		if !slices.Contains(refs, ref) {
			refs = append(refs, ref)
		}
	}
	for _, voice := range slices.Sorted(maps.Keys(e.VoiceGeneration)) {
		refs = append(refs, voiceReferencePrefix+voice)
	}
	refs = append(refs, e.authoringRefs()...)
	return append(refs, slices.Sorted(maps.Keys(e.Programs))...)
}

func (e savedEdits) writeAssets(tx *catalogTx, revision string) error {
	if len(e.Sources)+len(e.SourceHistory) != 0 {
		if _, err := tx.Exec(sourceRevisionSchema); err != nil {
			return err
		}
	}
	for _, source := range e.Sources {
		id := strings.TrimPrefix(source.Ref, sourcePrefix)
		// Retain the previous current text before replacing it.
		if _, err := tx.Exec(`INSERT INTO source_revisions (source_id, revision, body)
			SELECT id, revision, body FROM sources WHERE id = ? ON CONFLICT DO NOTHING`, id); err != nil {
			return err
		}
		version := source.Revision
		if version == "" {
			version = revision
		}
		if _, err := tx.Exec(`INSERT INTO sources (id, revision, digest, body) VALUES (?, ?, ?, ?)
			ON CONFLICT(id) DO UPDATE SET revision = excluded.revision, digest = excluded.digest, body = excluded.body`,
			id, version, RecipeDigest(source.Text), []byte(source.Text)); err != nil {
			return err
		}
	}
	for _, source := range e.SourceHistory {
		if _, err := tx.Exec(`INSERT INTO source_revisions (source_id, revision, body) VALUES (?, ?, ?)`,
			strings.TrimPrefix(source.Ref, sourcePrefix), source.Revision, []byte(source.Text)); err != nil {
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
