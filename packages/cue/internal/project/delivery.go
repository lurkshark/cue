package project

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"maps"
	"slices"
	"strings"
)

const (
	DeliveryPrefix      = "delivery:"
	DeliveryReviewStage = "delivery"
)

const deliveryCollection = "deliveries"

const deliverySchema = `CREATE TABLE IF NOT EXISTS program_deliveries (
	position INTEGER PRIMARY KEY,
	ref TEXT NOT NULL UNIQUE,
	receipt TEXT NOT NULL
) STRICT`

var (
	ErrRenderNotPublishable = errors.New("reference is not a committed program master")
	ErrStaleProgramRender   = errors.New("program render no longer matches the current project")
	ErrPublicationBlocked   = errors.New("program publication is blocked")
	ErrDeliveryMissing      = errors.New("delivery is not in this project")
)

type publication struct {
	Delivery string `json:"delivery"`
	Render   string `json:"render"`
}

type Delivery struct {
	MixArtifactRef
	Render     string                     `json:"render"`
	Settings   MasterProfile              `json:"settings"`
	Manifest   ProgramManifest            `json:"manifest"`
	Selections map[string][]takeSelection `json:"selections,omitempty"`
}

func (r *ChangeRun) Publish(ctx context.Context, render ScriptRender) (Delivery, error) {
	if !render.program {
		return Delivery{}, sceneProblem(ErrRenderNotPublishable, render.Ref, "use a saved program master from project.renders")
	}
	saved, err := r.base.publishableRender(ctx, render.Ref)
	if err != nil {
		return Delivery{}, err
	}
	delivery, err := r.base.deliveryReceipt(saved)
	if err != nil {
		return Delivery{}, err
	}
	committed, err := r.base.tx.publishedDelivery(delivery.Ref)
	if err != nil {
		return Delivery{}, err
	}
	staged := publication{Delivery: delivery.Ref, Render: saved.Ref}
	if committed.Ref == "" && !slices.Contains(r.publications, staged) {
		r.publications = append(r.publications, staged)
	}
	if committed.Ref != "" {
		return committed, nil
	}
	return delivery, nil
}

func (v *Inspection) publishableRender(ctx context.Context, ref string) (savedProgramRender, error) {
	saved, err := v.tx.programRenderForPublication(ref)
	if err != nil {
		return saved, err
	}
	if saved.Manifest.InputRevision != v.Revision {
		return saved, sceneProblem(ErrStaleProgramRender, ref, "render the current project revision")
	}
	if err := v.project.verifyMasterWAVChecked(saved.Ref, saved.Digest, ctx.Err); err != nil {
		return saved, err
	}
	if err := v.checkPublication(ref); err != nil {
		return saved, err
	}
	return saved, nil
}

func (e savedEdits) writeDeliveries(view *Inspection) error {
	for _, staged := range e.Publications {
		delivery, err := view.tx.publishedDelivery(staged.Delivery)
		if err != nil {
			return err
		}
		if delivery.Ref != "" {
			continue
		}
		saved, err := view.publishableRender(view.tx.ctx, staged.Render)
		if err != nil {
			return err
		}
		delivery, err = view.deliveryReceipt(saved)
		if err != nil {
			return err
		}
		if delivery.Ref != staged.Delivery {
			return missingDelivery(staged.Delivery)
		}
		receipt, err := json.Marshal(delivery)
		if err != nil {
			return err
		}
		if _, err := view.tx.Exec(deliverySchema); err != nil {
			return err
		}
		if _, err := view.tx.Exec("INSERT INTO program_deliveries (ref, receipt) VALUES (?, ?)", delivery.Ref, string(receipt)); err != nil {
			return err
		}
		if err := view.tx.recordOutput(delivery.Ref); err != nil {
			return err
		}
	}
	return nil
}

func (tx *catalogTx) programRenderForPublication(ref string) (savedProgramRender, error) {
	var saved savedProgramRender
	ineligible := sceneProblem(ErrRenderNotPublishable, ref, "use a saved program master reference")
	id, ok := strings.CutPrefix(ref, RenderPrefix)
	if !ok || !validMediaDigest(id) {
		return saved, ineligible
	}
	exists, err := tx.hasDeliveryTable("program_renders")
	if err != nil {
		return saved, err
	}
	if !exists {
		return saved, ineligible
	}
	var receipt string
	err = tx.QueryRow(`SELECT receipt FROM program_renders WHERE ref = ?`, ref).Scan(&receipt)
	if errors.Is(err, sql.ErrNoRows) {
		return saved, ineligible
	}
	if err != nil {
		return saved, err
	}
	if err := json.Unmarshal([]byte(receipt), &saved); err != nil {
		return saved, sceneProblem(ErrMixArtifactStore, ref, err.Error())
	}
	if saved.Ref != ref || saved.Digest != saved.Manifest.Digest || saved.Manifest.MasterMeasurements == nil {
		return saved, sceneProblem(ErrMixArtifactStore, ref, "the stored master or its mastering manifest is inconsistent")
	}
	return saved, nil
}

func (p *Project) verifyProgramMaster(saved savedProgramRender) error {
	return p.verifyMasterWAV(saved.Ref, saved.Digest)
}

func (p *Project) verifyMasterWAV(ref, digest string) error {
	return p.verifyMasterWAVChecked(ref, digest, nil)
}

func (p *Project) verifyMasterWAVChecked(ref, digest string, check func() error) error {
	file, err := p.openRenderWAV(ref, digest)
	if err != nil {
		return err
	}
	defer file.Close()
	var reader io.Reader = file
	if check != nil {
		reader = programCheckedReader{file, check}
	}
	if err := copyRenderWAV(io.Discard, reader, ref, digest); err != nil {
		if check != nil {
			if stopped := check(); stopped != nil {
				return stopped
			}
		}
		if errors.Is(err, ErrMixArtifactStore) {
			return err
		}
		return sceneProblem(ErrMixArtifactStore, ref, err.Error())
	}
	return nil
}

func (v *Inspection) checkPublication(ref string) error {
	scenes, err := v.Scenes()
	if err != nil {
		return err
	}
	active := make(map[string]bool, len(scenes))
	for _, scene := range scenes {
		active[scene.Ref] = true
	}
	issues, err := v.tx.issues("", false)
	if err != nil {
		return err
	}
	var blockers []string
	for _, issue := range issues {
		if (active[ScenePrefix+programSceneID(issue.Scene)] || issue.programRecheck()) && openDeliveryIssue(issue) {
			blockers = append(blockers, "resolve "+IssuePrefix+issue.ID)
		}
	}
	approvals, err := v.approvals()
	if err != nil {
		return err
	}
	for _, scene := range scenes {
		status, err := approvals.status(scene.Ref)
		if err != nil {
			return err
		}
		if status.State != ApprovalApproved {
			blockers = append(blockers, "record a current approval for "+scene.Ref)
		}
	}
	if len(blockers) != 0 {
		return sceneProblem(ErrPublicationBlocked, ref, strings.Join(blockers, ", "))
	}
	return nil
}

func openDeliveryIssue(issue Issue) bool {
	return issue.Verification == nil && issue.SupersededBy == ""
}

func (v *Inspection) deliveryReceipt(saved savedProgramRender) (Delivery, error) {
	delivery := saved.delivery(v.Project)
	approvals, err := v.approvals()
	if err != nil {
		return delivery, err
	}
	delivery.Selections = make(map[string][]takeSelection)
	for _, chapter := range saved.Manifest.Chapters {
		selected := approvals.selections[programSceneID(chapter.Scene)]
		for _, job := range slices.Sorted(maps.Keys(selected)) {
			if take := selected[job]; take != "" {
				delivery.Selections[chapter.Scene] = append(delivery.Selections[chapter.Scene], takeSelection{
					Scene: chapter.Scene, Job: job, Take: TakePrefix + take,
				})
			}
		}
	}
	return delivery, nil
}

func (saved savedProgramRender) delivery(projectID string) Delivery {
	settings := MasterProfile{}
	if saved.Manifest.MasterMeasurements != nil {
		settings = saved.Manifest.MasterProfile
	}
	return Delivery{
		MixArtifactRef: MixArtifactRef{Ref: deliveryRef(projectID, saved.Ref), Digest: saved.Digest},
		Render:         saved.Ref,
		Settings:       settings,
		Manifest:       saved.Manifest,
	}
}

func deliveryRef(projectID, renderRef string) string {
	return DeliveryPrefix + fingerprint(projectID, renderRef)
}

func (p *Project) ShowDelivery(ref string) (Identity, Delivery, error) {
	tx, err := p.beginCatalog(catalogRead)
	if err != nil {
		return Identity{}, Delivery{}, err
	}
	if tx != nil {
		defer tx.close()
	}
	receipt, err := tx.publishedDelivery(ref)
	if err != nil {
		return Identity{}, Delivery{}, err
	}
	if receipt.Ref == "" {
		return Identity{}, Delivery{}, missingDelivery(ref)
	}
	identity, err := tx.identity(p.initial)
	return identity, receipt, err
}

func (tx *catalogTx) deliveryRender(ref string) (savedProgramRender, error) {
	delivery, err := tx.publishedDelivery(ref)
	if err != nil {
		return savedProgramRender{}, err
	}
	if delivery.Ref == "" {
		return savedProgramRender{}, missingDelivery(ref)
	}
	saved, err := tx.programRenderForPublication(delivery.Render)
	if err == nil && (saved.Digest != delivery.Digest || saved.Manifest.InputRevision != delivery.Manifest.InputRevision) {
		err = sceneProblem(ErrMixArtifactStore, ref, "the stored render differs from the published receipt")
	}
	return saved, err
}

func missingDelivery(ref string) error {
	return sceneProblem(ErrDeliveryMissing, ref, "use a delivery reference from project.deliveries")
}

func (tx *catalogTx) publishedDelivery(ref string) (Delivery, error) {
	var delivery Delivery
	id, ok := strings.CutPrefix(ref, DeliveryPrefix)
	if !ok || !validMediaDigest(id) {
		return delivery, missingDelivery(ref)
	}
	exists, err := tx.hasDeliveryTable("program_deliveries")
	if err != nil || !exists {
		return delivery, err
	}
	var receipt string
	err = tx.QueryRow("SELECT receipt FROM program_deliveries WHERE ref = ?", ref).Scan(&receipt)
	if errors.Is(err, sql.ErrNoRows) {
		return delivery, nil
	}
	if err != nil {
		return delivery, err
	}
	err = json.Unmarshal([]byte(receipt), &delivery)
	return delivery, err
}

func (r *ChangeRun) Deliveries(base bool) ([]Delivery, error) {
	if err := r.observe(deliveryCollection); err != nil {
		return nil, err
	}
	tx := r.base.tx
	deliveries, err := tx.deliveryHistory()
	if err != nil || base {
		return deliveries, err
	}
	for _, staged := range r.publications {
		saved, err := tx.programRenderForPublication(staged.Render)
		if err != nil {
			return nil, err
		}
		delivery, err := r.base.deliveryReceipt(saved)
		if err != nil {
			return nil, err
		}
		deliveries = append(deliveries, delivery)
	}
	return deliveries, nil
}

func (tx *catalogTx) programRenderRefs(scene string) ([]string, error) {
	exists, err := tx.hasDeliveryTable("program_renders")
	if err != nil || !exists {
		return nil, err
	}
	rows, err := tx.Query(`SELECT ref FROM program_renders
		WHERE ? = '' OR EXISTS (SELECT 1 FROM json_each(receipt, '$.manifest.chapters')
			WHERE json_extract(value, '$.scene') = ?) ORDER BY rowid DESC`, scene, scene)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var refs []string
	for rows.Next() {
		var ref string
		if err := rows.Scan(&ref); err != nil {
			return nil, err
		}
		refs = append(refs, ref)
	}
	return refs, rows.Err()
}

func (tx *catalogTx) programRender(ref string) (savedProgramRender, error) {
	var saved savedProgramRender
	var receipt string
	if err := tx.QueryRow(`SELECT receipt FROM program_renders WHERE ref = ?`, ref).Scan(&receipt); err != nil {
		return saved, err
	}
	err := json.Unmarshal([]byte(receipt), &saved)
	return saved, err
}

func (d Delivery) reviewSource() ReviewSource {
	return ReviewSource{
		Ref: d.Ref, Stage: DeliveryReviewStage, delivery: &d.Manifest,
		ProbeResult: (PerformanceEdit{Digest: d.Digest, Frames: d.Manifest.Frames}).Probe(),
	}
}

func (tx *catalogTx) deliveryHistory() ([]Delivery, error) {
	deliveries := []Delivery{}
	exists, err := tx.hasDeliveryTable("program_deliveries")
	if err != nil || !exists {
		return deliveries, err
	}
	rows, err := tx.Query("SELECT receipt FROM program_deliveries ORDER BY position")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var receipt string
		var delivery Delivery
		if err := rows.Scan(&receipt); err != nil {
			return nil, err
		}
		if err := json.Unmarshal([]byte(receipt), &delivery); err != nil {
			return nil, err
		}
		deliveries = append(deliveries, delivery)
	}
	return deliveries, rows.Err()
}

func (tx *catalogTx) deliveryVersion() (string, error) {
	exists, err := tx.hasDeliveryTable("program_deliveries")
	if err != nil || !exists {
		return "0", err
	}
	var version string
	err = tx.QueryRow("SELECT COALESCE(MAX(position), 0) FROM program_deliveries").Scan(&version)
	return version, err
}

func (tx *catalogTx) hasDeliveryTable(name string) (bool, error) {
	if tx == nil {
		return false, nil
	}
	var exists bool
	err := tx.QueryRow(`SELECT EXISTS(SELECT 1 FROM sqlite_schema WHERE type = 'table' AND name = ?)`, name).Scan(&exists)
	return exists, err
}
