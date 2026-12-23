package hosted

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"go.starlark.net/starlark"

	"github.com/lurkshark/cue/packages/cue/internal/cliargs"
	"github.com/lurkshark/cue/packages/cue/internal/project"
)

// EditorialContext supplies the same clock and playback scope as the commands.
type EditorialContext struct {
	Root, Override string
	Now            func() time.Time
}

func editorialArgs(scope string, args ...string) []string {
	if scope == "" {
		return args
	}
	return append([]string{"--project", scope}, args...)
}

func editorialQuery(name string, read func(*object, string, string) (any, error)) func(*object) (starlark.Value, error) {
	return func(o *object) (starlark.Value, error) {
		return bind(o, name, func(thread *starlark.Thread, b *starlark.Builtin, args starlark.Tuple, kwargs []starlark.Tuple) (starlark.Value, error) {
			var scene, target string
			if err := starlark.UnpackArgs(b.Name(), args, kwargs, "scene?", &scene, "target?", &target); err != nil {
				return nil, err
			}
			value, err := read(o, scene, target)
			if err != nil {
				return nil, &Error{Operation: b.Name(), Err: err}
			}
			return summaryValue(thread, value)
		})
	}
}

func billingQuery(name string, read func(*object) (any, error)) func(*object) (starlark.Value, error) {
	return func(o *object) (starlark.Value, error) {
		return bind(o, name, func(thread *starlark.Thread, b *starlark.Builtin, args starlark.Tuple, kwargs []starlark.Tuple) (starlark.Value, error) {
			if err := starlark.UnpackArgs(b.Name(), args, kwargs); err != nil {
				return nil, err
			}
			value, err := read(o)
			if err != nil {
				return nil, &Error{Operation: b.Name(), Err: err}
			}
			return summaryValue(thread, value)
		})
	}
}

func budgetQuery(o *object) (any, error) {
	return o.view().Budget()
}

func jobsQuery(o *object) (any, error) {
	attempts, err := o.view().SpendAttempts()
	if err != nil {
		return nil, err
	}
	return cliargs.BillingJobs(o.host.editorial.Root, attempts), nil
}

func statusQuery(o *object, scene, target string) (any, error) {
	view := o.view()
	next := editorialArgs(o.host.editorial.Override, "next")
	filter := func(approvals []project.ApprovalStatus) []project.ApprovalStatus {
		if target != "" {
			return slices.DeleteFunc(slices.Clone(approvals), func(a project.ApprovalStatus) bool { return a.Target != target })
		}
		return approvals
	}
	if scene != "" {
		id := strings.TrimPrefix(scene, project.ScenePrefix)
		status, err := view.SceneStatus(id)
		if err != nil {
			return nil, &Error{Subject: &id, Err: err}
		}
		// Use an explicit non-omitted approvals field for an empty filter result.
		return struct {
			project.Identity
			project.SceneStatus
			Approvals []project.ApprovalStatus `json:"approvals"`
			NextArgs  []string                 `json:"next_args"`
		}{view.Identity, status, filter(status.Approvals), next}, nil
	}
	state, err := view.Status()
	if err != nil {
		return nil, err
	}
	return struct {
		project.Identity
		Sources       []project.SourceSummary  `json:"sources"`
		Scenes        []project.SceneStatus    `json:"scenes"`
		RetiredScenes []project.SceneStatus    `json:"retired_scenes"`
		Voices        []project.VoiceSummary   `json:"voices"`
		Approvals     []project.ApprovalStatus `json:"approvals"`
		NextArgs      []string                 `json:"next_args"`
	}{state.Identity, state.Sources, state.Scenes, state.RetiredScenes, state.Voices, filter(state.Approvals), next}, nil
}

func historyQuery(o *object, scene, target string) (any, error) {
	view := o.view()
	if id, ok := strings.CutPrefix(target, project.IssuePrefix); ok {
		history, err := view.IssueHistory(scene, target)
		return struct {
			project.Identity
			Ref      string               `json:"ref"`
			History  []project.IssueEvent `json:"history"`
			NextArgs []string             `json:"next_args"`
		}{view.Identity, target, history, editorialArgs(o.host.editorial.Root, "issues", id)}, err
	}
	if target == "brief" {
		history, err := view.BriefHistory()
		return struct {
			project.Identity
			Ref      string                     `json:"ref"`
			History  []project.BriefReplacement `json:"history"`
			NextArgs []string                   `json:"next_args"`
		}{view.Identity, target, history, editorialArgs(o.host.editorial.Override, "next")}, err
	}
	if strings.HasPrefix(target, project.ProposalPrefix) {
		if scene != "" {
			if _, _, err := view.Proposals(scene, target, o.host.editorial.Now()); err != nil {
				return nil, err
			}
		}
		receipt, err := view.ProposalHistory(target)
		return struct {
			project.Identity
			Receipt  *project.ProposalReceipt `json:"receipt"`
			NextArgs []string                 `json:"next_args"`
		}{view.Identity, receipt, editorialArgs(o.host.editorial.Override, "show", target)}, err
	}
	history, err := view.DecisionHistory(scene, target)
	return struct {
		project.DecisionHistory
		NextArgs []string `json:"next_args"`
	}{history, editorialArgs(o.host.editorial.Override, "next")}, err
}

func issuesQuery(o *object, scene, target string) (any, error) {
	view := o.view()
	issues, err := view.Issues(scene, target)
	if err != nil {
		return nil, err
	}
	type issuePlayback struct {
		project.Issue
		ListenArgs []string `json:"listen_args"`
	}
	records := make([]issuePlayback, 0, len(issues))
	for _, issue := range issues {
		args := cliargs.IssuePlayback(issue.Ref, issue.StartMS, issue.EndMS, view.Project, o.host.editorial.Root)
		records = append(records, issuePlayback{issue, args})
	}
	return struct {
		project.Identity
		Issues []issuePlayback `json:"issues"`
	}{view.Identity, records}, nil
}

func proposalsQuery(o *object, scene, target string) (any, error) {
	view := o.view()
	now := o.host.editorial.Now()
	summaries, detail, err := view.Proposals(scene, target, now)
	if err != nil {
		return nil, err
	}
	if detail != nil {
		return struct {
			project.Identity
			project.Proposal
			NextArgs []string `json:"next_args"`
		}{view.Identity, *detail, editorialArgs(o.host.editorial.Override, "listen", target)}, nil
	}
	next := []string{"help", "run"}
	if len(summaries) != 0 {
		next = editorialArgs(o.host.editorial.Override, "show", summaries[0].ID)
	}
	return struct {
		project.Identity
		Proposals []project.ProposalSummary `json:"proposals"`
		NextArgs  []string                  `json:"next_args"`
	}{view.Identity, summaries, next}, nil
}

func projectIssue(o *object) (starlark.Value, error) {
	return bind(o, "issue", func(_ *starlark.Thread, b *starlark.Builtin, args starlark.Tuple, kwargs []starlark.Tuple) (starlark.Value, error) {
		var scene string
		var report *starlark.Dict
		if err := starlark.UnpackArgs(b.Name(), args, kwargs, "scene", &scene, "report", &report); err != nil {
			return nil, err
		}
		if err := o.requireWorking(); err != nil {
			return nil, err
		}
		encoder := reportEncoder{deadline: o.host.deadline, maxBytes: o.host.remaining}
		if err := encoder.value(report, 0); err != nil {
			return nil, err
		}
		if err := o.host.debitCapture(int64(encoder.buf.Len())); err != nil {
			return nil, err
		}
		issue, err := o.host.working.FileIssue(scene, encoder.buf.Bytes())
		if err != nil {
			return nil, &Error{Operation: b.Name(), Err: err}
		}
		handle := relatedObject(o, "Issue", issue.ID)
		handle.revision = issue.IssueVersion
		return handle, nil
	})
}

func issueVersion(o *object) (starlark.Value, error) {
	version, err := o.view().IssueVersion(o.id)
	return starlark.String(version), err
}

func issueResolve(o *object) (starlark.Value, error) {
	return bind(o, "resolve", func(_ *starlark.Thread, b *starlark.Builtin, args starlark.Tuple, kwargs []starlark.Tuple) (starlark.Value, error) {
		var action, version, reason string
		if len(args) > 1 {
			return nil, fmt.Errorf("%s requires version and reason by keyword", b.Name())
		}
		if err := starlark.UnpackArgs(b.Name(), args, kwargs, "action", &action, "version", &version, "reason", &reason); err != nil {
			return nil, err
		}
		if err := o.requireWorking(); err != nil {
			return nil, err
		}
		issue, err := o.host.working.ResolveIssue(o.id, version, action, reason)
		if err != nil {
			return nil, &Error{Operation: b.Name(), Err: err}
		}
		return starlark.String(issue.IssueVersion), nil
	})
}

func issueVerify(o *object) (starlark.Value, error) {
	return bind(o, "verify", func(_ *starlark.Thread, b *starlark.Builtin, args starlark.Tuple, kwargs []starlark.Tuple) (starlark.Value, error) {
		var version string
		var check project.IssueVerification
		if len(args) > 4 {
			return nil, fmt.Errorf("%s requires version and evidence by keyword", b.Name())
		}
		if err := starlark.UnpackArgs(b.Name(), args, kwargs, "outcome", &check.Outcome, "ref", &check.Ref,
			"start_ms", &check.StartMS, "end_ms", &check.EndMS, "version", &version, "evidence", &check.Evidence); err != nil {
			return nil, err
		}
		if err := o.requireWorking(); err != nil {
			return nil, err
		}
		issue, err := o.host.working.VerifyIssue(o.id, version, check)
		if err != nil {
			return nil, &Error{Operation: b.Name(), Err: err}
		}
		return starlark.String(issue.IssueVersion), nil
	})
}
