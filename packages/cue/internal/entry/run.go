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

func Run(args []string, in io.Reader, out, errOut io.Writer) int {
	value, problem := execute(args, in)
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

func execute(args []string, in io.Reader) (any, *diagnostic) {
	if (len(args) == 1 && (args[0] == "help" || args[0] == "--help")) || (len(args) == 2 && (args[0] == "scene" || args[0] == "repair") && args[1] == "--help") {
		return map[string]string{"guidance": offlineHelp}, nil
	}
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
	case len(args) == 11 && args[0] == "verify" && args[2] == "--revision" && args[4] == "--heard" && args[7] == "--result" && args[9] == "--note":
		return p.verify(args[1], args[3], args[5], args[6], args[8], args[10])
	case len(args) == 4 && args[0] == "policy" && args[2] == "--preference":
		return p.setPolicy(args[1], args[3])
	case len(args) == 4 && args[0] == "apply" && args[2] == "--reason":
		return p.apply(args[1], args[3], "")
	case len(args) == 6 && args[0] == "apply" && args[2] == "--reason" && args[4] == "--producer-choice":
		if !meaningful(args[5]) {
			return nil, producerRequired
		}
		return p.apply(args[1], args[3], args[5])
	case len(args) == 6 && args[0] == "undo" && args[2] == "--revision" && args[4] == "--reason":
		return p.undo(args[1], args[3], args[5])
	case len(args) > 1 && args[0] == "run" && args[1] == "--apply":
		return p.direct(args[2:], in)
	case args[0] == "run":
		return p.runRecipe(args[1:], in)
	case len(args) == 8 && args[0] == "issue" && args[2] == "--revision" && args[4] == "--expect" && args[6] == "--compare":
		return p.cite(args[1], args[3], args[5], args[7])
	case len(args) == 2 && args[0] == "show" && args[1] == "issue":
		return p.showIssue()
	case len(args) == 2 && args[0] == "show" && args[1] == "notes":
		return p.showNotes()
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
	case len(args) == 2 && args[0] == "show":
		return p.showOption(args[1])
	case (len(args) == 4 || len(args) == 6) && args[0] == "review" && args[len(args)-2] == "--out":
		return p.reviewOption(args[1], args[2:])
	default:
		return nil, usage
	}
}

const offlineHelp = `Start with cue init PATH in a new folder, then cue --project PATH next. Inside the production or any subfolder use cue next. Pass each item of next_args as a separate argument to cue. Replace placeholders and example content with your own material.

Import a UTF-8 story. Use cue show source:story to read it. Save choices with cue brief --approach TEXT --audience TEXT and optional --sound TEXT. Follow next to choose a strategy and adapt the scene JSON example. Inspect cue show brief and cue show scene.

Check a recording with cue probe FILE. Use cue import take FILE for one mono or stereo 16-bit PCM WAV. Review with cue review take:performance START END --out PATH using source frames, zero-based with exclusive end, up to ten seconds per new WAV. Listen before reporting. Use note_args only for the range actually heard, replacing NOTE with your observation. Resume with cue next and read this revision's history with cue show notes.

The saved script is fixed. Note discrepancies in a listening report. If a WAV is too large for playback, request shorter frame ranges with review and continue at the exclusive end.

` + issueHelp + "\n\n" + recipeHelp + "\n\n" + proposeHelp + "\n\n" + choiceHelp + "\n\n" + verifyHelp + "\n\n" + directHelp
