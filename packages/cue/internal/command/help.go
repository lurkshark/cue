package command

import (
	"strconv"
	"strings"
)

type helpPage struct {
	Topic   string   `json:"topic,omitempty"`
	Usage   []string `json:"usage"`
	Summary string   `json:"summary"`
}

var helpTopics = []struct {
	name, usage, summary string
}{
	{"init", "cue init PATH", "Create a Cue project in a new or empty directory."},
	{"next", "cue [--project PATH] next", "Show what the selected project needs next."},
	{"eval", "cue eval EXPR", "Return the JSON value of one expression without staging edits or producing reports or audio."},
	{"run", "cue run FILE | - | -e CODE", "Preview a Starlark script from a file, standard input or inline code."},
	{"apply", "cue apply CHANGE --reason TEXT", "Commit a saved change from a preview and return its receipt."},
	{"help", "cue help [TOPIC]", "List available commands or show help for a command."},
	{"--version", "cue --version", "Show version and build information for this executable."},
}

func helpFlag(arg string) bool { return arg == "--help" || arg == "-h" }

func help() helpPage {
	page := helpPage{Summary: "Cue audio production."}
	for _, topic := range helpTopics {
		page.Usage = append(page.Usage, topic.usage)
	}
	return page
}

func findHelp(name string) (helpPage, bool) {
	for _, topic := range helpTopics {
		if topic.name == name {
			return helpPage{Topic: name, Usage: []string{topic.usage}, Summary: topic.summary}, true
		}
	}
	return helpPage{}, false
}

func topicHelp(name string) (any, *diagnostic) {
	if page, ok := findHelp(name); ok {
		return page, nil
	}
	var closest []string
	nearest := len([]rune(name)) + len("--version") + 1
	for _, topic := range helpTopics {
		distance := editDistance(name, topic.name)
		if distance < nearest {
			closest = closest[:0]
			nearest = distance
		}
		if distance == nearest {
			closest = append(closest, topic.name)
		}
	}
	return nil, problem("USAGE", "Unknown help topic "+quote(name)+".",
		"Try cue help "+strings.Join(closest, " or cue help ")+".")
}

func usage(message string) *diagnostic {
	return problem("USAGE", message, strings.Join(help().Usage, "\n"))
}

func quote(name string) string { return strconv.Quote(name) }

func editDistance(name, topic string) int {
	input, target := []rune(name), []rune(topic)
	older, previous, current := make([]int, len(target)+1), make([]int, len(target)+1), make([]int, len(target)+1)
	for j := range previous {
		previous[j] = j
	}
	for i, char := range input {
		current[0] = i + 1
		for j, other := range target {
			cost := 0
			if char != other {
				cost = 1
			}
			value := min(previous[j+1]+1, current[j]+1, previous[j]+cost)
			if i > 0 && j > 0 && char == target[j-1] && input[i-1] == other {
				value = min(value, older[j-1]+1)
			}
			current[j+1] = value
		}
		older, previous, current = previous, current, older
	}
	return previous[len(target)]
}
