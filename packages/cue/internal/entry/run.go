package entry

import (
	"encoding/json"
	"fmt"
	"io"
)

type diagnostic struct {
	Code string `json:"code"`
	Hint string `json:"hint"`
}

func Run(args []string, _ io.Reader, out, errOut io.Writer) int {
	value, problem := execute(args)
	exit := 0
	if problem != nil {
		value = map[string]any{"error": problem}
		exit = 1
	}
	if err := json.NewEncoder(out).Encode(value); err != nil {
		fmt.Fprintln(errOut, "Writing Cue result:", err)
		return 1
	}
	return exit
}

func execute(args []string) (any, *diagnostic) {
	if len(args) == 2 && args[0] == "init" {
		return create(args[1])
	}
	usage := &diagnostic{"USAGE", "Try cue init PATH or cue [--project PATH] next."}
	var root string
	if len(args) >= 2 && args[0] == "--project" {
		root, args = args[1], args[2:]
		if root == "" {
			return nil, usage
		}
	}
	if len(args) != 1 || args[0] != "next" {
		return nil, usage
	}
	p, problem := resolve(root)
	if problem != nil {
		return nil, problem
	}
	return p.next(), nil
}

func (p *project) next() any {
	return map[string]any{
		"project": p.ID, "revision": p.Revision,
		"stage":     "source",
		"guidance":  "Import the story. Replace PATH with the path to your UTF-8 text file.",
		"next_args": []string{"import", "source", "PATH", "--id", "story"},
	}
}
