package project

import (
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"strings"
)

const (
	DeliveryPrefix      = "delivery:"
	DeliveryReviewStage = "delivery"
)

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

type DeliveryRef struct {
	Ref string `json:"ref"`
}

type Delivery struct {
	MixArtifactRef
	Settings MasterProfile   `json:"settings"`
	Manifest ProgramManifest `json:"manifest"`
}

func (p *Project) PublishProgram(ref string) (Identity, Delivery, error) {
	tx, err := p.beginCatalog(catalogWrite)
	if err != nil {
		return Identity{}, Delivery{}, err
	}
	if tx != nil {
		defer tx.close()
	}
	saved, err := tx.programRenderForPublication(ref)
	if err != nil {
		return Identity{}, Delivery{}, err
	}
	identity, err := tx.identity(p.initial)
	if err != nil {
		return Identity{}, Delivery{}, err
	}
	view := &Inspection{Identity: identity, tx: tx, project: p}
	if saved.Manifest.InputRevision != identity.Revision || view.programRenderStale(saved) {
		return Identity{}, Delivery{}, sceneProblem(ErrStaleProgramRender, ref, "render the current revision and assembly inputs")
	}
	if err := p.verifyProgramMaster(saved); err != nil {
		return Identity{}, Delivery{}, err
	}
	if err := view.checkPublication(saved); err != nil {
		return Identity{}, Delivery{}, err
	}
	delivery := saved.delivery(identity.Project)
	receipt, err := json.Marshal(delivery)
	if err != nil {
		return Identity{}, Delivery{}, err
	}
	if _, err := tx.Exec(deliverySchema); err != nil {
		return Identity{}, Delivery{}, err
	}
	if _, err := tx.Exec(`INSERT INTO program_deliveries (ref, receipt) VALUES (?, ?)
		ON CONFLICT (ref) DO NOTHING`, delivery.Ref, string(receipt)); err != nil {
		return Identity{}, Delivery{}, err
	}
	return identity, delivery, tx.Commit()
}

func (tx *catalogTx) programRenderForPublication(ref string) (savedProgramRender, error) {
	var saved savedProgramRender
	ineligible := sceneProblem(ErrRenderNotPublishable, ref, "use the program master reference returned by cue render program")
	id, ok := strings.CutPrefix(ref, MixArtifactPrefix)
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
	file, err := p.openRenderWAV(ref, digest)
	if err != nil {
		return err
	}
	defer file.Close()
	if err := copyRenderWAV(io.Discard, file, ref, digest); err != nil {
		if errors.Is(err, ErrMixArtifactStore) {
			return err
		}
		return sceneProblem(ErrMixArtifactStore, ref, err.Error())
	}
	return nil
}

func (v *Inspection) checkPublication(saved savedProgramRender) error {
	issues, err := v.tx.issues("", true)
	if err != nil {
		return err
	}
	for _, issue := range issues {
		if issue.Verification == nil && issue.SupersededBy == "" {
			return sceneProblem(ErrPublicationBlocked, saved.Ref, "resolve and verify "+IssuePrefix+issue.ID)
		}
	}
	approvals, err := v.approvals()
	if err != nil {
		return err
	}
	for _, chapter := range saved.Manifest.Chapters {
		status, err := approvals.status(chapter.Scene)
		if err != nil {
			return err
		}
		if status.State != ApprovalApproved {
			return sceneProblem(ErrPublicationBlocked, saved.Ref, "record a current approval for "+chapter.Scene)
		}
	}
	return nil
}

func (saved savedProgramRender) delivery(projectID string) Delivery {
	settings := MasterProfile{}
	if saved.Manifest.MasterMeasurements != nil {
		settings = saved.Manifest.MasterProfile
	}
	return Delivery{
		MixArtifactRef: MixArtifactRef{Ref: deliveryRef(projectID, saved.Ref), Digest: saved.Digest},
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
	saved, err := tx.deliveryRender(ref)
	if err != nil {
		return Identity{}, Delivery{}, err
	}
	identity, err := tx.identity(p.initial)
	return identity, saved.delivery(identity.Project), err
}

func (tx *catalogTx) deliveryRender(ref string) (savedProgramRender, error) {
	missing := sceneProblem(ErrDeliveryMissing, ref, "use a delivery reference from cue status or cue history in this project")
	id, ok := strings.CutPrefix(ref, DeliveryPrefix)
	if !ok || !validMediaDigest(id) || tx == nil {
		return savedProgramRender{}, missing
	}
	saved, err := tx.latestProgramRender()
	if err != nil {
		return saved, err
	}
	if saved.Ref != "" && deliveryRef(tx.projectID, saved.Ref) == ref {
		return saved, nil
	}
	refs, err := tx.programRenderRefs()
	if err != nil {
		return savedProgramRender{}, err
	}
	for _, render := range refs {
		if deliveryRef(tx.projectID, render) == ref {
			return tx.programRender(render)
		}
	}
	return savedProgramRender{}, missing
}

func (tx *catalogTx) programRenderRefs() ([]string, error) {
	exists, err := tx.hasDeliveryTable("program_renders")
	if err != nil || !exists {
		return nil, err
	}
	rows, err := tx.Query(`SELECT ref FROM program_renders ORDER BY rowid DESC`)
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

func (tx *catalogTx) deliveryHistory() ([]DeliveryRef, error) {
	refs := []DeliveryRef{}
	exists, err := tx.hasDeliveryTable("program_deliveries")
	if err != nil || !exists {
		return refs, err
	}
	rows, err := tx.Query(`SELECT ref FROM program_deliveries ORDER BY position`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var ref DeliveryRef
		if err := rows.Scan(&ref.Ref); err != nil {
			return nil, err
		}
		refs = append(refs, ref)
	}
	return refs, rows.Err()
}

func (tx *catalogTx) hasDeliveryTable(name string) (bool, error) {
	if tx == nil {
		return false, nil
	}
	var exists bool
	err := tx.QueryRow(`SELECT EXISTS(SELECT 1 FROM sqlite_schema WHERE type = 'table' AND name = ?)`, name).Scan(&exists)
	return exists, err
}
