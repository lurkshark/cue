package command

import (
	"errors"
	"fmt"
	"strings"

	"github.com/lurkshark/cue/packages/cue/internal/scripthost"
	"github.com/lurkshark/cue/packages/script"
)

type scriptOperands struct {
	script.Source
	inline    bool
	argument  map[string]string
	file      []namedFile
	cliInputs []string
}

type namedFile struct {
	name string
	path string
}

func parseScriptOperands(args []string, expression bool) (scriptOperands, *diagnostic) {
	operands := scriptOperands{argument: make(map[string]string)}
	files := make(map[string]bool)
	var programSeen, positionalOnly bool
	badProgram := "Use cue run FILE, cue run - or cue run -e CODE to preview a script."
	if expression {
		badProgram = "Use cue eval EXPR to evaluate one expression."
	}
	for i := 0; i < len(args); i++ {
		arg := args[i]
		if !positionalOnly {
			switch arg {
			case "--":
				positionalOnly = true
				continue
			case "--file", "--arg":
				if i+1 == len(args) {
					return operands, usage("Supply NAME=VALUE after " + arg + ".")
				}
				i++
				pair := args[i]
				name, value, ok := strings.Cut(pair, "=")
				if !ok || name == "" || arg == "--file" && value == "" {
					return operands, usage("Supply a name and value as " + arg + " NAME=VALUE.")
				}
				operands.cliInputs = append(operands.cliInputs, pair)
				if arg == "--file" {
					if files[name] {
						return operands, usage("File name " + quote(name) + " was supplied more than once.")
					}
					files[name] = true
					operands.file = append(operands.file, namedFile{name, value})
				} else {
					if _, exists := operands.argument[name]; exists {
						return operands, usage("Argument name " + quote(name) + " was supplied more than once.")
					}
					operands.argument[name] = value
				}
				continue
			case "-e":
				if !expression {
					if programSeen || i+1 == len(args) {
						return operands, usage(badProgram)
					}
					i++
					operands.inline, programSeen, operands.Text = true, true, args[i]
					continue
				}
			}
		}
		if programSeen || !expression && (arg == "" || !positionalOnly && arg != "-" && strings.HasPrefix(arg, "-")) {
			return operands, usage(badProgram)
		}
		programSeen = true
		if expression {
			operands.inline, operands.Text = true, arg
		} else {
			operands.Name = arg
			operands.cliInputs = append(operands.cliInputs, arg)
		}
	}
	if !programSeen {
		return operands, usage(badProgram)
	}
	return operands, nil
}

func readNamedFiles(operands []namedFile, limits scripthost.Limits) (map[string][]byte, *diagnostic) {
	files := make(map[string][]byte, len(operands))
	remaining := min(limits.FileBytes, limits.MemoryBytes)
	for _, file := range operands {
		data, err := readBoundedFile(file.path, remaining)
		if errors.Is(err, errFileTooLarge) {
			limit := scripthost.FileLimit
			if limits.MemoryBytes < limits.FileBytes {
				limit = scripthost.Limit(script.MemoryLimit)
			}
			problem := scriptDiagnostic(limit)
			problem.Subject = file.name
			return nil, problem
		}
		if err != nil {
			problem := problem("FILE_INPUT", fmt.Sprintf("Cannot read file %q: %s", file.name, err),
				"Supply a readable regular file with --file NAME=PATH.")
			problem.Subject = file.name
			return nil, problem
		}
		files[file.name] = data
		remaining -= int64(len(data))
	}
	return files, nil
}
