package scripthost

import (
	"strings"

	"github.com/lurkshark/cue/packages/script"
)

type OperationHelp struct {
	Name        string   `json:"name"`
	Description string   `json:"description"`
	Signature   string   `json:"signature"`
	Returns     string   `json:"returns"`
	Units       string   `json:"units"`
	Effects     string   `json:"effects"`
	ErrorCodes  []string `json:"error_codes"`
	Example     string   `json:"example"`
	Requires    string   `json:"requires,omitempty"`
}

// OperationHelpPages describes the same declarations that are bound at runtime.
func OperationHelpPages() []OperationHelp {
	h := new(host)
	operations := script.Operations(script.Request{Operations: h.operations(), Types: h.types()})
	pages := make([]OperationHelp, 0, len(operations))
	for _, op := range operations {
		if op.Name == "scene.placements_for_sound" {
			continue
		}
		example, requires, _ := strings.Cut(op.Example, "\x00")
		effects := "Read-only"
		if op.Effect {
			effects = "Run only. " + op.Description
		}
		pages = append(pages, OperationHelp{
			Name: op.Name, Description: op.Description, Signature: op.Signature, Returns: op.Returns,
			Units: op.Units, Effects: effects, ErrorCodes: op.ErrorCodes, Example: example, Requires: requires,
		})
	}
	return append(pages,
		OperationHelp{
			Name: "files", Signature: `files["NAME"]`, Description: "Access a file named by --file.",
			Returns: "file", Units: unitless, Effects: "Read-only", ErrorCodes: []string{"USAGE", "FILE_INPUT", "SCRIPT_ERROR", "LIMIT_EXCEEDED"},
			Example: `report(files["story"].text)`, Requires: "Pass a UTF-8 file with --file story=PATH, replacing PATH with its path.",
		},
		OperationHelp{
			Name: "args", Signature: `args["NAME"]`, Description: "Access an argument named by --arg.",
			Returns: "string or declared recipe argument type", Units: unitless, Effects: "Read-only", ErrorCodes: []string{"USAGE", "RECIPE_ARGUMENT", "SCRIPT_ERROR", "LIMIT_EXCEEDED"},
			Example: `report(args["label"])`, Requires: "Pass --arg label=rehearsal.",
		},
		OperationHelp{
			Name: "load", Signature: "load(module, symbol, ...)", Description: "Import names from a committed project library.",
			Returns: "library exports bound to script names", Units: unitless, Effects: "Read-only in run",
			ErrorCodes: []string{"NO_PROJECT", "RECIPE_REF", "RECIPE_NOT_FOUND", "RECIPE_HEADER", "SCRIPT_ERROR", "LIMIT_EXCEEDED"},
			Example: `load("project:lib/labels.star", "label")
report(label("rehearsal"))`, Requires: "Apply the change staged by the cue help project.add_library example.",
		},
	)
}

const unitless = "None"

func document(op script.Operation, signature, description, returns, units, example string, codes ...string) script.Operation {
	op.Signature, op.Description, op.Returns, op.Units, op.Example = signature, description, returns, units, example
	op.ErrorCodes = append([]string{"SCRIPT_ERROR", "LIMIT_EXCEEDED"}, codes...)
	return op
}

func requiring(example, setup string) string { return example + "\x00" + setup }

const (
	changeLookup        = `project.change("CHANGE_ID")`
	savedChangeRequired = "Save a change with cue run and replace CHANGE_ID with its ID."
)
