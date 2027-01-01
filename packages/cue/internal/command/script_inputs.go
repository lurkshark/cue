package command

import (
	"fmt"
	"os"
	"path/filepath"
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

func readNamedFiles(operands []namedFile) (map[string]scripthost.NamedFile, func(), *diagnostic) {
	files := make(map[string]scripthost.NamedFile, len(operands))
	closeFiles := func() {
		for _, file := range files {
			file.File.Close()
		}
	}
	for _, file := range operands {
		input, err := openNamedFile(file.path)
		if err != nil {
			closeFiles()
			problem := problem("FILE_INPUT", fmt.Sprintf("Cannot read file %q: %s", file.name, err),
				"Supply a readable regular file with --file NAME=PATH.")
			problem.Subject = file.name
			return nil, nil, problem
		}
		files[file.name] = input
	}
	return files, closeFiles, nil
}

func openNamedFile(path string) (scripthost.NamedFile, error) {
	absolute := path
	if !filepath.IsAbs(path) {
		dir, err := os.Getwd()
		if err != nil {
			return scripthost.NamedFile{}, err
		}
		absolute = dir + string(filepath.Separator) + path
	}
	info, err := os.Stat(absolute)
	if err != nil {
		return scripthost.NamedFile{}, err
	}
	if !info.Mode().IsRegular() {
		return scripthost.NamedFile{}, fmt.Errorf("path %q must name a regular file", path)
	}
	file, err := os.Open(absolute)
	if err != nil {
		return scripthost.NamedFile{}, err
	}
	opened, err := file.Stat()
	if err != nil || !os.SameFile(info, opened) {
		file.Close()
		return scripthost.NamedFile{}, fmt.Errorf("file %q changed while opening it", path)
	}
	return scripthost.NamedFile{File: file, Path: absolute, Size: opened.Size()}, nil
}
