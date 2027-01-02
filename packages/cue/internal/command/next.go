package command

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/lurkshark/cue/packages/cue/internal/project"
	"github.com/lurkshark/cue/packages/mix"
)

type nextResponse struct {
	project.Identity
	Delivery  *project.WorkDelivery `json:"delivery"`
	Review    project.WorkListening `json:"review"`
	Editorial project.WorkEditorial `json:"editorial"`
	Approvals project.WorkApprovals `json:"approvals"`
	project.WorkStep
	Field     string                       `json:"field,omitempty"`
	Policy    string                       `json:"policy"`
	Open      int                          `json:"open"`
	Choices   []project.WorkStrategyChoice `json:"choices,omitempty"`
	Range     *project.WorkRange           `json:"range,omitempty"`
	Omissions map[string]nextOmission      `json:"omissions,omitempty"`
}

type nextOmission struct {
	Omitted    int    `json:"omitted"`
	Expression string `json:"expression"`
}

func next(root, ref string, now func() time.Time, rateAvailable func(string, string) bool) (any, *diagnostic) {
	p, issue := resolveProject(root)
	if issue != nil {
		return nil, issue
	}
	defer p.Close()
	view, err := p.Inspect(context.Background())
	if err != nil {
		return nil, catalogDiagnostic(err)
	}
	defer view.Close()

	run := project.NewChangeRun(view, p, now())
	status, err := run.WorkStatus(ref, true, mix.ReadOptions{})
	if err != nil {
		switch {
		case errors.Is(err, project.ErrStatusRef):
			return nil, usage(err.Error())
		case errors.Is(err, project.ErrIssueMissing), errors.Is(err, project.ErrSceneMissing),
			errors.Is(err, project.ErrVoiceMissing), errors.Is(err, project.ErrChangeNotFound), errors.Is(err, project.ErrOrderMissing):
			return nil, scriptDiagnostic(err)
		default:
			return nil, catalogDiagnostic(err)
		}
	}
	step, open, choices, err := run.WorkGuidance(status, rateAvailable)
	if err != nil {
		return nil, catalogDiagnostic(err)
	}
	response := nextResponse{Identity: view.Identity, Delivery: status.Production.Delivery, Review: status.Listening,
		Editorial: status.Editorial, Approvals: status.Approvals, WorkStep: step, Policy: status.Policy.Policy, Open: open, Choices: choices}
	response.Review.Coverage = nil
	if status.Production.Intake != nil {
		response.Field = status.Production.Intake.Field
	}
	if root != "" {
		if encoded, _ := json.Marshal(root); len(encoded) > 400 {
			root = "<project>"
			response.Fill = append(response.Fill, "project")
		}
		response.NextArgs = append([]string{"--project", root}, response.NextArgs...)
		if response.Delivery != nil && len(response.Delivery.PlayArgs) > 0 {
			response.Delivery.PlayArgs = append([]string{"--project", root}, response.Delivery.PlayArgs...)
		}
	}
	for _, item := range response.Editorial.Items {
		if item.Kind == "applied_check" && slices.Contains(step.NextArgs, "listen") {
			response.Range = item.Range
			break
		}
	}
	return boundNext(response, status.ScopeExpression(), root), nil
}

func boundNext(response nextResponse, status, root string) nextResponse {
	if encoded, _ := json.Marshal(status); len(encoded) > 450 {
		status = "project.status()"
	}
	response.Omissions = make(map[string]nextOmission)
	lists := []nextList{
		nextListFor(&response.Editorial.Items, "editorial", status+`["editorial"]["items"]`),
		nextListFor(&response.Review.Remaining, "remaining", status+`["listening"]["remaining"]`),
		nextListFor(&response.Approvals.Blocking, "blocking", status+`["approvals"]["blocking"]`),
		nextListFor(&response.Review.Heard, "heard", status+`["listening"]["heard"]`),
		nextListFor(&response.Choices, "choices", "project.strategies"),
	}
	if response.Delivery != nil {
		lists = append(lists, nextListFor(&response.Delivery.ChangedScenes, "changed_scenes", status+`["production"]["delivery"]["changed_scenes"]`))
	}
	for _, list := range lists {
		list.retain(0, response.Omissions)
	}
	args := response.NextArgs
	if root != "" {
		args = args[2:]
	}
	permissionApply := len(args) != 0 && args[0] == "apply" && slices.Contains(args, "--permit-generation")
	editorial := &lists[0]
	if permissionApply {
		// Generation permissions are disclosed by the first editorial item.
		editorial.retain(1, response.Omissions)
	}
	if !fitsNext(response) && response.Range != nil {
		response.Range = nil // The same range remains in the editorial row.
	}
	if !fitsNext(response) {
		editorial.retain(0, response.Omissions)
		response.WorkStep = project.WorkStep{
			Task: "Open the production status for the next item.", Reason: "The full details exceed the size of the next response.",
			Actor: response.Actor, Learn: []string{"cue help project.status"},
			NextArgs: []string{"eval", status}, Fill: []string{},
		}
		if root != "" {
			response.NextArgs = append([]string{"--project", root}, response.NextArgs...)
			if root == "<project>" {
				response.Fill = append(response.Fill, "project")
			}
		}
	} else if permissionApply {
		editorial.kept = 1
	}
	if !fitsNext(response) && response.Delivery != nil {
		// Keep the playable reference. The command options can be recovered
		// from the detailed status if a scope contains an oversized ID.
		response.Delivery.PlayArgs = nil
	}
	for n := 1; n <= 12; n++ {
		for i := range lists {
			list := &lists[i]
			if n > list.count || list.kept != n-1 {
				continue
			}
			list.retain(n, response.Omissions)
			if fitsNext(response) {
				list.kept = n
			} else {
				list.retain(n-1, response.Omissions)
			}
		}
	}
	return response
}

type nextList struct {
	count, kept int
	retain      func(int, map[string]nextOmission)
}

func nextListFor[T any](items *[]T, name, expression string) nextList {
	source := *items
	return nextList{
		count: len(source),
		retain: func(keep int, omissions map[string]nextOmission) {
			*items = source[:keep]
			if keep < len(source) {
				omissions[name] = nextOmission{len(source) - keep, fmt.Sprintf("%s[%d:]", expression, keep)}
			} else {
				delete(omissions, name)
			}
		},
	}
}

func fitsNext(response nextResponse) bool {
	data, err := json.Marshal(response)
	return err == nil && len(data)+1 < 8000
}
