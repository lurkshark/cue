package project

import (
	"crypto/rand"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/lurkshark/cue/packages/cue/internal/media"
)

func (c *savedMediaCopy) remapProposals() error {
	if !c.tx.hasProposals {
		return nil
	}
	records, err := c.tx.proposalRecords("")
	if err != nil {
		return err
	}
	ids := make(map[string]string, len(records))
	for _, record := range records {
		id, ok := strings.CutPrefix(record.ID, ProposalPrefix)
		if !ok || !catalogID.MatchString(id) || ids[record.ID] != "" ||
			record.ProjectID != "" && record.ProjectID != c.parent.ID() ||
			record.Checksum != "" && record.Checksum != record.checksum() {
			return sceneProblem(ErrSaveEvidence, record.ID, "the frozen proposal does not match its capture")
		}
		ids[record.ID] = ProposalPrefix + rand.Text()
	}
	if c.tx.hasProposalReceipts {
		if _, err := c.tx.Exec(`PRAGMA defer_foreign_keys = ON`); err != nil {
			return err
		}
	}
	for _, record := range records {
		if err := c.remapProposal(record, ids); err != nil {
			return err
		}
	}
	return nil
}

func (c *savedMediaCopy) remapProposal(record proposalRecord, ids map[string]string) error {
	old, local := record.ID, ids[record.ID]
	if err := c.copyProposalMedia(record, local); err != nil {
		return err
	}
	if c.tx.hasProposalReceipts {
		receipt, err := c.tx.proposalReceipt(c.parent.ID(), old)
		if err != nil {
			return err
		}
		if receipt != nil {
			receipt.Proposal = local
			body, err := json.Marshal(receipt)
			if err != nil {
				return err
			}
			if _, err := c.tx.Exec(`UPDATE proposal_receipts SET project_id = ?, comparison_id = ?, proposal_id = ?, body = ?
				WHERE project_id = ? AND proposal_id = ?`, c.child.ID(), ids[record.ComparisonID], local, body, c.parent.ID(), old); err != nil {
				return err
			}
		}
	}
	record.ID, record.ProjectID = local, c.child.ID()
	record.ComparisonID = ids[record.ComparisonID]
	if record.Checksum != "" && record.ComparisonID == "" {
		return sceneProblem(ErrSaveEvidence, old, "the saved comparison is missing its first option")
	}
	for i, sibling := range record.Siblings {
		record.Siblings[i] = ids[sibling]
		if record.Siblings[i] == "" {
			return sceneProblem(ErrSaveEvidence, old, "the saved comparison is missing a sibling option")
		}
	}
	for i := range record.Windows {
		id := "preview:" + rand.Text()
		record.Windows[i].ID, record.Previews[i] = id, id
	}
	// A previously selectable record keeps its original base and expiry.
	// A staged content change advances the child's revision, making that
	// record stale through the same comparison checks used in its parent.
	if record.Checksum != "" {
		record.Checksum = record.checksum()
	}
	body, err := json.Marshal(record)
	if err != nil {
		return err
	}
	updated, err := c.tx.Exec(`UPDATE proposals SET id = ?, body = ? WHERE id = ?`, local, body, old)
	if err != nil {
		return err
	}
	if n, err := updated.RowsAffected(); err != nil {
		return err
	} else if n != 1 {
		return sceneProblem(ErrSaveEvidence, old, "the catalog does not contain the captured option")
	}
	return nil
}

func (c *savedMediaCopy) copyProposalMedia(record proposalRecord, local string) error {
	fail := func(reason string) error { return sceneProblem(ErrSaveEvidence, record.ID, reason) }
	if record.Renderer != (proposalRenderer{media.StereoRate, 2, "pcm16", record.Renderer.Frames}) ||
		len(record.Windows) == 0 || len(record.Windows) != len(record.Previews) {
		return fail("the frozen renderer or window list is invalid")
	}
	for i, window := range record.Windows {
		if window.ID != record.Previews[i] || window.Digest != record.PreviewDigest ||
			window.ExpiresAt != record.ExpiresAt || window.StartFrame < 0 ||
			window.EndFrame <= window.StartFrame || window.EndFrame > record.Renderer.Frames ||
			window.DurationMS != media.DurationMS(window.EndFrame-window.StartFrame, media.StereoRate) {
			return fail("a frozen window no longer matches its preview")
		}
	}
	if err := record.checkProgramWindows(); err != nil {
		return fail(err.Error())
	}
	for _, input := range record.Dependencies {
		if c.copied[input.Source.originalName()] != input.Source.Digest || !validMediaDigest(input.Source.Digest) {
			return sceneProblem(ErrSaveEvidence, input.Source.Ref, "the proposal's original recording is missing or damaged")
		}
		if input.PriorRef != "" && (c.copied[editWAVName(input.PriorRef)] != input.PriorSHA || !validMediaDigest(input.PriorSHA)) {
			return sceneProblem(ErrSaveEvidence, input.PriorRef, "the proposal's prior edit is missing or damaged")
		}
	}
	if !c.child.programProposalInputsAvailable(c.tx, record.Program) {
		return fail("a frozen program input is missing or damaged")
	}
	var ops proposalOperations
	if err := json.Unmarshal(record.Operations, &ops); err != nil {
		return fail(err.Error())
	}
	assets := make(map[string]string, len(ops.Performance)+1)
	for scene, edit := range ops.Performance {
		assets[scene] = edit.Digest
	}
	if record.Program == nil {
		scene, ok := strings.CutPrefix(record.Source.Scene, ScenePrefix)
		if !ok {
			return fail("the preview's scene is missing")
		}
		if digest, changed := assets[scene]; changed && digest != record.PreviewDigest {
			return fail("the frozen operations and preview disagree about the scene audio")
		}
		assets[scene] = record.PreviewDigest
	} else {
		if err := c.copyFile(record.ID, proposalProgramWAVName(record.ID), proposalProgramWAVName(local), record.PreviewDigest); err != nil {
			return err
		}
	}
	for _, scene := range slices.Sorted(maps.Keys(assets)) {
		if !catalogID.MatchString(scene) {
			return fail(fmt.Sprintf("invalid scene %q in frozen audio", scene))
		}
		if err := c.copyFile(record.ID, proposalWAVName(record.ID, scene), proposalWAVName(local, scene), assets[scene]); err != nil {
			return err
		}
	}
	return nil
}
