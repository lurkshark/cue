package project

import (
	"database/sql"
	"encoding/json"
	"errors"
	"strings"

	"github.com/lurkshark/cue/packages/mix"
)

const scriptIssueResultsSchema = `
CREATE TABLE IF NOT EXISTS script_issue_results (
	version TEXT PRIMARY KEY,
	based_on TEXT NOT NULL UNIQUE,
	body TEXT NOT NULL
) STRICT;
CREATE TABLE IF NOT EXISTS script_issue_replacements (
	version TEXT NOT NULL,
	take TEXT NOT NULL,
	PRIMARY KEY(version, take)
) STRICT;
CREATE TABLE IF NOT EXISTS script_issue_recording_choices (
	version TEXT PRIMARY KEY,
	job TEXT NOT NULL,
	prior_take TEXT NOT NULL
) STRICT;
CREATE TABLE IF NOT EXISTS script_issue_revisions (
	target TEXT NOT NULL,
	revision TEXT NOT NULL
) STRICT;`

type scriptIssueResult struct {
	Window   ReviewSpan
	Mix      scriptMixRecord
	Program  *ScriptProgram `json:",omitempty"`
	Ref      string
	Recheck  bool   `json:",omitempty"`
	Moved    bool   `json:",omitempty"`
	Revision string `json:",omitempty"`
}

func (result *scriptIssueResult) usesProgramMaster() bool {
	if result == nil || result.Program == nil || !result.Recheck {
		return false
	}
	profile := result.Program.deliveryProfile()
	return profile.GainDB != 0 || profile.LoudnessLUFS != nil
}

func (result *scriptIssueResult) programDigest() string {
	if result.usesProgramMaster() {
		return result.Program.deliveryFingerprint()
	}
	return result.Program.source().Digest
}

func (c *catalogTx) hasTable(name string) (bool, error) {
	if c == nil {
		return false, nil
	}
	var exists bool
	err := c.QueryRow("SELECT EXISTS(SELECT 1 FROM sqlite_schema WHERE type = 'table' AND name = ?)", name).Scan(&exists)
	return exists, err
}

func (c *catalogTx) scriptIssueResultAfter(version string) (string, *scriptIssueResult, error) {
	if exists, err := c.hasTable("script_issue_results"); err != nil || !exists {
		return "", nil, err
	}
	var next string
	var data []byte
	err := c.QueryRow("SELECT version, body FROM script_issue_results WHERE based_on = ?", version).Scan(&next, &data)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil, nil
	}
	if err != nil {
		return "", nil, err
	}
	var result scriptIssueResult
	err = json.Unmarshal(data, &result)
	return next, &result, err
}

func (c *catalogTx) saveScriptIssueResult(issue Issue, result scriptIssueResult) error {
	if _, err := c.Exec(scriptIssueResultsSchema); err != nil {
		return err
	}
	data, err := json.Marshal(result)
	if err != nil {
		return err
	}
	version := newIssueVersion()
	if _, err := c.Exec("INSERT INTO script_issue_results VALUES (?, ?, ?)", version, issue.IssueVersion, string(data)); err != nil {
		return err
	}
	_, err = c.Exec("UPDATE review_issues SET version = ? WHERE id = ?", version, issue.ID)
	return err
}

func (c *catalogTx) recordIssueDecisionRevision(target, revision string) error {
	if _, err := c.Exec(scriptIssueResultsSchema); err != nil {
		return err
	}
	_, err := c.Exec("INSERT INTO script_issue_revisions VALUES (?, ?)", target, revision)
	return err
}

func (p *Project) verifyScriptIssueResult(tx *catalogTx, issue Issue, check *IssueVerification) error {
	target := IssuePrefix + issue.ID
	if err := p.verifyIssueEvidence(tx, issue.Scene, issue.issueInput); err != nil {
		return sceneProblem(ErrVerificationResult, target, "restore the exact evidence or file a new report")
	}
	if issue.Resolution.Action == "accept" && issue.Result == nil {
		if check.StartMS > issue.StartMS || check.EndMS < issue.EndMS {
			return sceneProblem(ErrVerificationResult, target, "include the entire reported passage on the cited recording's clock")
		}
		source := issue.ScriptEvidence.Source
		frames := source.Frames / source.SampleRate * mix.WorkingRate
		frames += (source.Frames%source.SampleRate*mix.WorkingRate + source.SampleRate - 1) / source.SampleRate
		if _, _, ok := workingIssueRange(check.StartMS, check.EndMS, frames); !ok {
			return sceneProblem(ErrVerificationResult, target, "use a range within the cited recording")
		}
		if check.Ref != "" && (check.Ref != issue.Ref || check.AudioSHA256 != issue.AudioSHA256) {
			return sceneProblem(ErrVerificationResult, target, "acceptance uses the cited audio")
		}
		check.Ref, check.AudioSHA256, check.Stage = issue.Ref, issue.AudioSHA256, issue.Stage
		return nil
	}
	if issue.Result == nil {
		return sceneProblem(ErrVerificationResult, target, "apply the repair or select the linked replacement before checking the committed mix")
	}
	if issue.Resolution.Action == "regenerate" {
		job, prior, err := tx.issueRecording(issue)
		if err != nil {
			return err
		}
		selected, err := tx.scriptTakeSelection(strings.TrimPrefix(issue.Scene, ScenePrefix), job)
		if err != nil {
			return err
		}
		linked, err := tx.scriptIssueReplacement(issue.resolutionVersion, selected)
		if err != nil {
			return err
		}
		if !linked || selected == prior {
			return sceneProblem(ErrVerificationResult, target, "select a replacement linked to this issue")
		}
	}
	if issue.Result.Program != nil {
		program := *issue.Result.Program
		from, to, ok := workingIssueRange(check.StartMS, check.EndMS, program.Frames)
		if needed := issue.Result.Window; !ok || from > needed.StartFrame || to < needed.EndFrame {
			return sceneProblem(ErrVerificationResult, target, "cover the entire check range on the committed program clock")
		}
		digest := issue.Result.programDigest()
		if check.Ref != "" && (check.Ref != programDependency || check.AudioSHA256 != digest) {
			return sceneProblem(ErrVerificationResult, target, "use the committed program for this issue")
		}
		if err := verifyIssueProgram(tx, p, program); err != nil {
			return err
		}
		check.Ref, check.AudioSHA256, check.Stage = programDependency, digest, ProgramReviewStage
		return nil
	}
	record := issue.Result.Mix
	from, to, ok := workingIssueRange(check.StartMS, check.EndMS, record.Frames)
	if needed := issue.Result.Window; !ok || from > needed.StartFrame || to < needed.EndFrame {
		return sceneProblem(ErrVerificationResult, target, "cover the entire check range on the committed scene mix clock")
	}
	digest := record.source().Digest
	if check.Ref != "" && (check.Ref != issue.Result.Ref && check.Ref != "mix-result:"+digest || check.AudioSHA256 != digest) {
		return sceneProblem(ErrVerificationResult, target, "use the committed scene mix for this issue")
	}
	if err := verifyIssueMix(tx, p, record); err != nil {
		return err
	}
	check.Ref, check.AudioSHA256, check.Stage = issue.Result.Ref, record.source().Digest, MixReviewStage
	return nil
}

func (c *catalogTx) issueRecording(issue Issue) (string, string, error) {
	if issue.resolutionVersion != "" {
		exists, err := c.hasTable("script_issue_recording_choices")
		if err != nil {
			return "", "", err
		}
		if exists {
			var job, take string
			err := c.QueryRow("SELECT job, prior_take FROM script_issue_recording_choices WHERE version = ?", issue.resolutionVersion).Scan(&job, &take)
			if !errors.Is(err, sql.ErrNoRows) {
				return job, take, err
			}
		}
	}
	switch issue.Stage {
	case RawReviewStage:
		take, err := c.requireTake(issue.Ref)
		return take.Job, take.Ref, err
	case EditReviewStage:
		if issue.ScriptEvidence != nil {
			key := strings.TrimPrefix(issue.Ref, EditPrefix)
			edit, err := c.scriptEdit(key, issue.ScriptEvidence.Source.Revision)
			_, job := splitScriptEditKey(key)
			return job, edit.Take, err
		}
	}
	selected, err := c.scriptTakeSelection(strings.TrimPrefix(issue.Scene, ScenePrefix), performanceJob)
	return performanceJob, selected, err
}

func (c *catalogTx) pinIssueRecording(issue Issue, version string) error {
	job, prior, err := c.issueRecording(issue)
	if err != nil {
		return err
	}
	if _, err := c.Exec(scriptIssueResultsSchema); err != nil {
		return err
	}
	_, err = c.Exec("INSERT INTO script_issue_recording_choices VALUES (?, ?, ?)", version, job, prior)
	return err
}

func (c *catalogTx) scriptIssueReplacement(version, take string) (bool, error) {
	if exists, err := c.hasTable("script_issue_replacements"); err != nil || !exists {
		return false, err
	}
	var linked bool
	err := c.QueryRow(`SELECT EXISTS(SELECT 1 FROM script_issue_replacements WHERE version = ? AND (? = '' OR take = ?))`,
		version, take, take).Scan(&linked)
	return linked, err
}
