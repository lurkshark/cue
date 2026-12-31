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
	return pages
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
