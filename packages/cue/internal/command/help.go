package command

import (
	"slices"
	"strconv"
	"strings"

	"github.com/lurkshark/cue/packages/cue/internal/names"
	"github.com/lurkshark/cue/packages/cue/internal/scripthost"
)

type helpPage struct {
	Topic      string                `json:"topic,omitempty"`
	Usage      []string              `json:"usage"`
	Summary    string                `json:"summary"`
	Example    string                `json:"example,omitempty"`
	Namespaces []string              `json:"namespaces,omitempty"`
	Topics     []string              `json:"topics,omitempty"`
	Steps      []string              `json:"steps,omitempty"`
	Previous   []string              `json:"previous,omitempty"`
	Next       []string              `json:"next,omitempty"`
	Examples   []workflowHelpExample `json:"examples,omitempty"`
	Operations []helpMatch           `json:"operations,omitempty"`
	Adaptation *workflowAdaptation   `json:"adaptation,omitempty"`
}

var helpCommands = []struct {
	name, usage, summary string
}{
	{"init", "cue init PATH", "Create a Cue project in a new or empty directory. Use " + initUsage + " to make an independent copy of a committed project."},
	{"next", "cue [--project PATH] next [REF]", "Show the latest playable output, the next action, and the remaining work. Use a scene, issue, voice, order, or change reference to focus the guidance."},
	{"eval", "cue eval EXPR [--file NAME=PATH] [--arg NAME=VALUE]", "Return the JSON value of one expression without staging edits or producing reports or audio."},
	{"run", "cue run FILE | - | -e CODE | @project/NAME | @builtin/NAME [--file NAME=PATH] [--arg NAME=VALUE]", "Preview a Starlark script or a named recipe."},
	{"apply", "cue apply CHANGE --reason TEXT [--permit-generation VOICE ...]", "Commit a saved change and return its receipt. Repeat --permit-generation once for each voice that needs permission."},
	{"budget", budgetUsage, "Show the project's spending limit, confirmed charges, outstanding holds, available funds and overruns in whole USD micros. Set the limit to zero to stop new purchases."},
	{"grant", grantUsage, "Record reported spending authority for one prepared order. Use a future RFC 3339 deadline or let the grant expire with the order."},
	{"submit", submitUsage, "Recover this order's saved responses, then send remaining authorized parts with up to four in flight. OpenRouter requires OPENROUTER_API_KEY. fal requires FAL_KEY and leaves parts pending for cue sync. Use --wait to collect queued parts of this order. Progress goes to stderr. The result lists each part with its state, take, charge and guidance."},
	{"sync", syncUsage, "Recover saved responses, collect queued fal recordings, reconcile OpenRouter charges, and compare provider prices with Cue's estimates. Report settled and open parts and the budget. Use --wait to repeat pending queue polls and billing lookups that may succeed."},
	{"listen", listenUsage, "Fetch one WAV page with an audio ID, exact range and source. In a run, use listen(audio, label=TEXT) to return an excerpt."},
	{"mcp", "cue mcp", "Offer eval, run and listen over the Model Context Protocol with WAV attachments."},
	{"attest", attestUsage, "Report the producer's editorial decision, report or withdraw hearing an exact audio range, or record a confirmed charge in whole USD micros."},
	{"check", checkUsage, "Check the whole program by default. Report the finished levels and chapter ranges, or verify selected recordings and scene mixes for the scenes named. Use --cold with a saved render reference to recompute from its originals. Long work reports progress on stderr. CUE_AUDIO_STATS=1 shows progress immediately."},
	{"render", renderUsage, "Keep the finished program and its chapters by default, or render the scenes named. Use --stems to retain the stems of layered scenes. Long work reports progress on stderr. CUE_AUDIO_STATS=1 shows progress immediately."},
	{"export", exportUsage, "Write a fresh copy of a render, scene mix, original take, sound, delivery, brief, script, voice, transcript, or compiled request."},
	{"storage", storageUsage, "Report project and playback sizes. Verify retained recordings, sounds, references, renders and evidence offline, or clear recomputable finished parts and expired playback. A backup keeps the same project identity and spending history. Only one project should keep ordering recordings because each has its own spending ledger."},
	{"help", "cue help [NAME | WORDS]", "Describe a command, workflow topic, namespace or script operation, or search the available help."},
	{"--version", "cue --version", "Show version and build information for this executable."},
}

var workflowTopics = []helpMatch{
	{"workflow", "Preview an edit, inspect its impact, and apply a saved change with a reason."},
	{"limits", "Inspect the effective script resource ceilings and result size limit."},
	{"plan-recordings", "Compile recording requests, estimate costs and program length, and export model inputs."},
	{"place-sounds", "Place sounds, adjust dry scene gain and review a mix."},
	{"recipes", "List built-in and committed project recipes and inspect their argument schemas."},
}

const workflowExample = `project.brief.update(title="The Lantern Room")
report(project.impact())
report(project.summary(fields=["title"]))`

func isRecipeTopic(name string) bool {
	return name == "recipes" || strings.HasPrefix(name, "@builtin/") || strings.HasPrefix(name, "@project/")
}

func helpFlag(arg string) bool { return arg == "--help" || arg == "-h" }

func commandUsage() []string {
	usage := make([]string, 0, len(helpCommands))
	for _, command := range helpCommands {
		usage = append(usage, command.usage)
	}
	return usage
}

func help() helpPage {
	page := helpPage{
		Usage: commandUsage(), Summary: "Cue audio production. Start with cue help adapt for a story-to-delivery walkthrough. Run the example in a project created with cue init PATH.",
		Example: workflowExample, Namespaces: scriptNamespaces(scripthost.OperationHelpPages()),
	}
	for _, topic := range workflowTopics {
		page.Topics = append(page.Topics, topic.Name)
	}
	for _, workflow := range productionHelpPages {
		page.Topics = append(page.Topics, workflow.Topic)
	}
	return page
}

func scriptNamespaces(operations []scripthost.OperationHelp) []string {
	var namespaces []string
	for _, op := range operations {
		if namespace, _, ok := strings.Cut(op.Name, "."); ok {
			namespaces = append(namespaces, namespace)
		}
	}
	slices.Sort(namespaces)
	return slices.Compact(namespaces)
}

func findHelp(name string) (helpPage, bool) {
	if name == "attest charge" {
		return helpPage{Topic: name, Usage: []string{chargeUsage},
			Summary: "Report a confirmed charge in whole USD micros, including zero. Give part:ID for a submitted part or openrouter:GENERATION_ID or fal:REQUEST_ID for outside spending. Use cue sync first when the provider's billing record can be checked.",
			Example: "cue attest charge part:p_28 1200 --reason 'Confirmed on the provider invoice'"}, true
	}
	if name == "attest decision" {
		return helpPage{Topic: name, Usage: []string{decisionUsage}, Summary: "Report the producer's approval, revision request, or note. Report approve or revise for an exact published delivery. Use choose on a saved change, choose an offered remedy on issue:ID, or set policy to delegated, consultative, or autonomous.",
			Example: "cue attest decision scene:01 approve --reason TEXT --revision REV"}, true
	}
	for _, command := range helpCommands {
		if command.name == name {
			return helpPage{Topic: name, Usage: []string{command.usage}, Summary: command.summary}, true
		}
	}
	return helpPage{}, false
}

type helpMatch struct {
	Name        string `json:"name"`
	Description string `json:"description"`
}

func topicHelp(root string, args []string, getenv func(string) string) (any, *diagnostic) {
	words := strings.Fields(strings.Join(args, " "))
	name := strings.Join(words, " ")
	if isRecipeTopic(name) {
		return recipeHelp(root, name, getenv)
	}
	if page, ok := findHelp(name); ok {
		return page, nil
	}
	for _, page := range productionHelpPages {
		if page.Topic == name {
			if name == "review" {
				page.Operations = namespaceMembers(name, scripthost.OperationHelpPages())
			}
			return page, nil
		}
	}
	switch name {
	case "limits":
		return limitsHelp(getenv)
	case "plan-recordings":
		return helpPage{Topic: name, Usage: []string{"cue help production.compile", "cue help production.plan", "cue help production.order", budgetUsage, grantUsage, submitUsage, syncUsage, chargeUsage, "cue export request:DIGEST PATH"}, Summary: "Plan a committed script with cue eval or report a plan from staged edits with cue run. Use cue run to prepare an order for committed inputs. Export one committed request by its digest to a fresh path."}, nil
	case "place-sounds":
		return helpPage{Topic: name, Usage: []string{"cue help scene.place", "cue help scene.add_envelope", "cue help scene.add_gap", "cue help scene.track", "cue help scene.suggest_mix", "cue help scene.mix.render", "cue help review.compare"}, Summary: "Place sounds and shape the dry performance. Check and render the committed mix after confirming its timing."}, nil
	case "workflow":
		return helpPage{
			Topic: name, Usage: []string{"cue help workflow"}, Summary: workflowTopics[0].Description, Example: workflowExample,
			Steps: []string{
				"Create a project with cue init PATH, then work in that directory or prefix commands with --project PATH.",
				"Save the example as draft.star and preview it with cue run draft.star. Review the reports and changes.",
				"Use cue apply CHANGE --reason TEXT with the returned change ID and your reason to commit the preview.",
				"Inspect the result with cue eval 'project.summary()'.",
			},
		}, nil
	}

	operations := scripthost.OperationHelpPages()
	namespaces := scriptNamespaces(operations)
	if slices.Contains(namespaces, name) {
		return struct {
			Topic      string      `json:"topic"`
			Operations []helpMatch `json:"operations"`
		}{name, namespaceMembers(name, operations)}, nil
	}

	index := slices.Clone(workflowTopics)
	for _, page := range productionHelpPages {
		index = append(index, helpMatch{page.Topic, page.Summary})
	}
	for _, command := range helpCommands {
		index = append(index, helpMatch{command.name, command.summary})
	}
	for _, op := range operations {
		qualified := strings.HasPrefix(name, "project.brief.") || strings.HasPrefix(name, "project.glossary.")
		if name == op.Name || qualified && strings.TrimPrefix(name, "project.") == op.Name {
			return op, nil
		}
		index = append(index, helpMatch{op.Name, op.Description})
	}
	if matches := searchHelp(strings.ToLower(name), index); len(matches) != 0 && !incompleteCommand(name, matches) {
		return struct {
			Matches []helpMatch `json:"matches"`
		}{matches}, nil
	}
	valid := namespaces
	for _, entry := range index {
		valid = append(valid, entry.Name)
	}
	return nil, problem("USAGE", "Unknown help topic "+quote(name)+".",
		"Try cue help "+strings.Join(names.Closest(name, valid), " or cue help ")+".")
}

func namespaceMembers(name string, operations []scripthost.OperationHelp) []helpMatch {
	var members []helpMatch
	for _, op := range operations {
		if strings.HasPrefix(op.Name, name+".") {
			members = append(members, helpMatch{op.Name, op.Description})
		}
	}
	return members
}

func searchHelp(phrase string, index []helpMatch) []helpMatch {
	if phrase == "" {
		return nil
	}
	words := strings.Fields(phrase)
	var matches [4][]helpMatch
	for _, entry := range index {
		name := strings.ToLower(entry.Name)
		description := strings.ToLower(entry.Description)
		switch {
		case strings.Contains(name, phrase):
			matches[0] = append(matches[0], entry)
		case containsWords(name, words):
			matches[1] = append(matches[1], entry)
		case strings.Contains(description, phrase):
			matches[2] = append(matches[2], entry)
		case containsWords(name+" "+description, words):
			matches[3] = append(matches[3], entry)
		}
	}
	return slices.Concat(matches[:]...)
}

func containsWords(text string, words []string) bool {
	for _, word := range words {
		if !strings.Contains(text, word) {
			return false
		}
	}
	return true
}

// Preserve the command lookup diagnostic for an unambiguous, one-letter
// truncation of a command. Broader queries remain ordinary search terms.
func incompleteCommand(query string, matches []helpMatch) bool {
	if len(matches) != 1 {
		return false
	}
	name := matches[0].Name
	_, command := findHelp(name)
	return command && len(name) == len(query)+1 && strings.HasPrefix(name, query)
}

func usage(message string) *diagnostic {
	return problem("USAGE", message, strings.Join(commandUsage(), "\n"))
}

func quote(name string) string { return strconv.Quote(name) }
