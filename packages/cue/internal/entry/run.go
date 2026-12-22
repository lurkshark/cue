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
	if len(args) == 2 && args[0] == "probe" {
		return probe(args[1])
	}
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
	if len(args) == 0 {
		return nil, usage
	}
	p, problem := resolve(root)
	if problem != nil {
		return nil, problem
	}
	switch {
	case len(args) == 1 && args[0] == "next":
		return p.next(), nil
	case len(args) == 5 && args[0] == "import" && args[1] == "source" && args[3] == "--id" && args[4] == "story":
		return p.importStory(args[2])
	case len(args) == 2 && args[0] == "show" && args[1] == "source:story":
		return p.showStory()
	case len(args) == 2 && args[0] == "scene":
		return p.addScene(args[1])
	case len(args) == 2 && args[0] == "show" && args[1] == "scene":
		return p.showScene()
	case len(args) == 3 && args[0] == "import" && args[1] == "take":
		return p.importTake(args[2])
	case len(args) == 9 && args[0] == "review" && args[1] == takeRef && args[2] == "--heard" && args[5] == "--note" && args[7] == "--revision":
		return p.recordNote(args[3], args[4], args[6], args[8])
	case len(args) == 6 && args[0] == "review" && args[1] == takeRef && args[4] == "--out":
		return p.review(args[2], args[3], args[5])
	case args[0] == "brief":
		return p.updateBrief(args[1:])
	case len(args) == 2 && args[0] == "show" && args[1] == "brief":
		return p.showBrief(), nil
	case len(args) == 3 && args[0] == "export" && args[1] == "brief":
		return p.exportBrief(args[2])
	default:
		return nil, usage
	}
}
