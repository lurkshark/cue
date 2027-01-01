package scripthost

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/lurkshark/cue/packages/script"
	"go.starlark.net/syntax"
)

var fieldsParameter = script.Parameter{Name: "fields", Optional: true}

func withSummary(members map[string]script.Operation, kind, example string) script.ObjectType {
	members["summary"] = document(script.Operation{
		Parameters: []script.Parameter{fieldsParameter},
		Invoke: func(call *script.Call) (any, error) {
			return projectFields(call.Receiver, call.Arguments["fields"], call.ReserveMemory, call.Check)
		},
	}, kind+".summary(fields=None)", "Return the default summary or select fields for a table.", "summary or table with fields and rows",
		"Times in milliseconds and exact positions in frames where present", example)
	return script.ObjectType{Members: members}
}

func resultOf(value any) (any, error) {
	if object, ok := value.(*script.Object); ok {
		summary, ok := object.Data.(scriptObject)
		if !ok {
			return nil, fmt.Errorf("%s has no result summary", object.Type)
		}
		return summary.result()
	}
	return value, nil
}

func omitResultDigests(value any) {
	switch value := value.(type) {
	case map[string]any:
		for key, field := range value {
			switch key {
			case "audio_sha256", "request_digest", "digest", "source_digest":
				delete(value, key)
			default:
				omitResultDigests(field)
			}
		}
	case []any:
		for _, item := range value {
			omitResultDigests(item)
		}
	}
}

func projectFields(value, fields any, reserve func(int64) (func(), error), check func() error) (any, error) {
	if fields == nil {
		return resultOf(value)
	}
	if object, ok := value.(*script.Object); ok && object.Type != "request" {
		var err error
		value, err = resultOf(value)
		if err != nil {
			return nil, err
		}
	}
	columns, ok := fields.([]any)
	if !ok {
		return nil, fmt.Errorf("fields must be a list of strings or None")
	}
	for _, column := range columns {
		if _, ok := column.(string); !ok {
			return nil, fmt.Errorf("fields must be a list of strings")
		}
	}
	items, collection := value.([]any)
	if !collection {
		items = []any{value}
	}
	if _, err := reserve(int64(len(items)) * (32 + 16*int64(len(columns)))); err != nil {
		return nil, err
	}
	rows := make([]any, len(items))
	for i, item := range items {
		if err := check(); err != nil {
			return nil, err
		}
		var selector interface {
			selectResultField(string) (any, bool, error)
		}
		if object, ok := item.(*script.Object); ok {
			selector, _ = object.Data.(interface {
				selectResultField(string) (any, bool, error)
			})
		}
		item, err := resultOf(item)
		if err != nil {
			return nil, err
		}
		summary, ok := item.(map[string]any)
		if !ok {
			return nil, fmt.Errorf("fields requires objects or dictionaries with named fields")
		}
		row := make([]any, len(columns))
		for j, column := range columns {
			name := column.(string)
			row[j] = summary[name]
			if selector != nil {
				selected, found, err := selector.selectResultField(name)
				if err != nil {
					return nil, err
				}
				if found {
					row[j] = selected
				}
			}
		}
		rows[i] = row
	}
	return map[string]any{"fields": columns, "rows": rows}, nil
}

type summaryReceiver struct{ value any }

func (s summaryReceiver) result() (any, error) { return s.value, nil }

func summaryBinding(call *script.Call) (any, error) {
	value := call.Arguments["value"]
	switch value.(type) {
	case []any:
		return &script.Object{Type: "collection", Data: summaryReceiver{value}}, nil
	case map[string]any:
		return &script.Object{Type: "impact", Data: summaryReceiver{value}}, nil
	default:
		return value, nil
	}
}

// The script engine represents collections and impacts as native lists and
// dictionaries. Adapt their summary selector at the original call site so
// their indexing, iteration and other built-in operations stay native.
func bindSummarySelectors(request *script.Request, expression bool, check func() error) error {
	source := request.Source.Text
	if !strings.Contains(source, "summary") && !strings.Contains(source, "placements") {
		return nil
	}
	var root syntax.Node
	var err error
	if expression {
		root, err = syntax.ParseExpr(request.Source.Name, source, 0)
	} else {
		options := syntax.FileOptions{TopLevelControl: true, GlobalReassign: true}
		root, err = options.Parse(request.Source.Name, source, 0)
	}
	if err != nil {
		return nil // Let the engine issue its usual source diagnostic.
	}
	if err := check(); err != nil {
		return err
	}

	identifiers := make(map[string]bool)
	var selectors, filters []*syntax.DotExpr
	syntax.Walk(root, func(node syntax.Node) bool {
		if node != nil && err == nil {
			err = check()
		}
		if err != nil {
			return false
		}
		switch node := node.(type) {
		case *syntax.CallExpr:
			if member, ok := node.Fn.(*syntax.DotExpr); ok && member.Name.Name == "placements" {
				filters = append(filters, member)
			}
		case *syntax.Ident:
			identifiers[node.Name] = true
		case *syntax.DotExpr:
			if node.Name.Name == "summary" {
				selectors = append(selectors, node)
			}
		}
		return true
	})
	if err != nil || len(selectors)+len(filters) == 0 {
		return err
	}
	helper := "_cue_summary_receiver"
	for suffix := 1; identifiers[helper]; suffix++ {
		helper = "_cue_summary_receiver_" + strconv.Itoa(suffix)
	}
	insertions := make([]sourceInsertion, 0, 2*len(selectors))
	starts := make(map[syntax.Expr]syntax.Position)
	for _, selector := range selectors {
		if err := check(); err != nil {
			return err
		}
		start := receiverStart(selector.X, starts)
		insertions = append(insertions, sourceInsertion{start, helper + "("}, sourceInsertion{selector.Dot, ")"})
	}
	for _, filter := range filters {
		insertions = append(insertions, sourceInsertion{syntax.End(filter.Name), "_for_sound"})
	}
	request.Source.Text = insertSource(source, insertions)
	// The command already checked the original source size. The generated
	// receiver wrappers introduce no user-controlled source beyond that limit.
	request.Limits.SourceBytes += len(request.Source.Text) - len(source)
	request.Operations[helper] = script.Operation{Parameters: []script.Parameter{{Name: "value"}}, Invoke: summaryBinding}
	return check()
}

// Cache the start of a primary expression so a chain of selectors is linear.
func receiverStart(expr syntax.Expr, starts map[syntax.Expr]syntax.Position) syntax.Position {
	if pos, ok := starts[expr]; ok {
		return pos
	}
	var start syntax.Position
	switch expr := expr.(type) {
	case *syntax.DotExpr:
		start = receiverStart(expr.X, starts)
	case *syntax.CallExpr:
		start = receiverStart(expr.Fn, starts)
	case *syntax.IndexExpr:
		start = receiverStart(expr.X, starts)
	case *syntax.SliceExpr:
		start = receiverStart(expr.X, starts)
	default:
		start = syntax.Start(expr)
	}
	starts[expr] = start
	return start
}

type sourceInsertion struct {
	position syntax.Position
	text     string
}

func insertSource(source string, insertions []sourceInsertion) string {
	slices.SortStableFunc(insertions, func(a, b sourceInsertion) int {
		if a.position.Line != b.position.Line {
			return int(a.position.Line - b.position.Line)
		}
		return int(a.position.Col - b.position.Col)
	})
	var result strings.Builder
	result.Grow(len(source))
	offset := 0
	line, column := int32(1), int32(1)
	for _, item := range insertions {
		start := offset
		for line < item.position.Line || column < item.position.Col {
			char, size := utf8.DecodeRuneInString(source[offset:])
			switch char {
			case '\r':
				if offset+size < len(source) && source[offset+size] == '\n' {
					size++
				}
				line, column = line+1, 1
			case '\n':
				line, column = line+1, 1
			default:
				column++
			}
			offset += size
		}
		result.WriteString(source[start:offset])
		result.WriteString(item.text)
	}
	result.WriteString(source[offset:])
	return result.String()
}
