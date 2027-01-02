package sandbox

import (
	"fmt"
	"strconv"
	"strings"
	"unicode/utf8"

	"go.starlark.net/starlark"
)

// Text can expand a shared value many times without allocating any of its
// inputs again. Count the expanded representation before Starlark renders it.
type textSize struct {
	budget    *memoryBudget
	operation string
	bytes     uint64
	path      map[starlark.Value]bool
}

func (m *memoryBudget) checkTextBuiltin(name string, args starlark.Tuple, kwargs []starlark.Tuple) error {
	sep := " "
	switch name {
	case "repr", "str":
		if len(args) != 1 || len(kwargs) != 0 {
			return nil
		}
		if name == "str" {
			switch arg := args[0].(type) {
			case starlark.String:
				return nil
			case starlark.Bytes:
				return m.checkTranscode(string(arg))
			}
		}
	default:
		if starlark.UnpackArgs(name, nil, kwargs, "sep?", &sep) != nil {
			return nil
		}
	}
	size := textSize{budget: m, operation: name}
	for i, value := range args {
		if i > 0 {
			if err := size.add(len(sep)); err != nil {
				return err
			}
		}
		if err := size.value(value, name == "repr", 0); err != nil {
			return err
		}
	}
	return m.reserve(size.bytes)
}

func (m *memoryBudget) checkTranscode(text string) error {
	if utf8.ValidString(text) {
		return nil
	}
	size := textSize{budget: m}
	if err := size.add(len(text)); err != nil {
		return err
	}
	for len(text) != 0 {
		r, width := utf8.DecodeRuneInString(text)
		text = text[width:]
		if r == utf8.RuneError && width == 1 {
			if err := size.add(2); err != nil {
				return err
			}
		}
	}
	return m.reserve(size.bytes)
}

func (s *textSize) add(n int) error {
	if uint64(n) > s.budget.limit-s.bytes {
		return s.budget.fail()
	}
	s.bytes += uint64(n)
	return nil
}

// depth counts enclosing collections. Scalars and cycle markers end the path.
func (s *textSize) value(value starlark.Value, quoted bool, depth int) error {
	switch v := value.(type) {
	case starlark.String:
		if !quoted {
			return s.add(len(v))
		}
		return s.quote(string(v), 2)
	case starlark.Bytes:
		return s.quote(string(v), 3)
	case *starlark.List:
		if s.path[v] {
			return s.add(5) // [...]
		}
		defer s.enter(v)()
		return s.elements(v, 2, depth)
	case starlark.Tuple:
		// A singleton tuple has a trailing comma.
		if len(v) == 1 {
			return s.elements(v, 3, depth)
		}
		return s.elements(v, 2, depth)
	case *starlark.Set:
		return s.elements(v, 7, depth)
	case *starlark.Dict:
		if s.path[v] {
			return s.add(5) // {...}
		}
		if err := s.checkDepth(depth); err != nil {
			return err
		}
		defer s.enter(v)()
		if err := s.add(2 + 2*v.Len() + 2*max(0, v.Len()-1)); err != nil {
			return err
		}
		for key, item := range v.Entries() {
			if err := s.value(key, true, depth+1); err != nil {
				return err
			}
			if err := s.value(item, true, depth+1); err != nil {
				return err
			}
		}
	case starlark.Int:
		if n, ok := v.Int64(); ok {
			return s.add(len(strconv.FormatInt(n, 10)))
		}
		// A lower bound on decimal digits avoids rendering a big integer
		// just to determine whether rendering fits.
		return s.add((v.BigInt().BitLen()-1)*3/10 + 1)
	default:
		return s.add(len(v.String()))
	}
	return nil
}

func (s *textSize) enter(value starlark.Value) func() {
	if s.path == nil {
		s.path = make(map[starlark.Value]bool)
	}
	s.path[value] = true
	return func() { delete(s.path, value) }
}

func (s *textSize) checkDepth(depth int) error {
	if depth >= maxValueDepth {
		return &Error{Operation: s.operation, Message: fmt.Sprintf("value exceeds %d levels of nesting", maxValueDepth)}
	}
	return nil
}

func (s *textSize) elements(values starlark.Iterable, delimiters, depth int) error {
	if err := s.checkDepth(depth); err != nil {
		return err
	}
	if err := s.add(delimiters + 2*max(0, starlark.Len(values)-1)); err != nil {
		return err
	}
	for value := range starlark.Elements(values) {
		if err := s.value(value, true, depth+1); err != nil {
			return err
		}
	}
	return nil
}

func (s *textSize) quote(text string, delimiters int) error {
	if err := s.add(len(text) + delimiters); err != nil {
		return err
	}
	for len(text) != 0 {
		r, width := utf8.DecodeRuneInString(text)
		text = text[width:]
		switch {
		case r == utf8.RuneError && width == 1:
			if err := s.add(3); err != nil {
				return err
			}
		case r == '"' || r == '\\' || strings.ContainsRune("\a\b\f\n\r\t\v", r):
			if err := s.add(1); err != nil {
				return err
			}
		case !strconv.IsPrint(r):
			escaped := 6
			if r < ' ' || r == 0x7f {
				escaped = 4
			} else if r >= 0x10000 {
				escaped = 10
			}
			if err := s.add(escaped - width); err != nil {
				return err
			}
		}
	}
	return nil
}

func (m *memoryBudget) checkInterpolation(format string, argument starlark.Value) error {
	size := textSize{budget: m, operation: "%"}
	args, ok := argument.(starlark.Tuple)
	if !ok {
		args = starlark.Tuple{argument}
	}
	for index := 0; ; index++ {
		literal, rest, found := strings.Cut(format, "%")
		if err := size.add(len(literal)); err != nil {
			return err
		}
		if !found {
			return m.reserve(size.bytes)
		}
		if after, escaped := strings.CutPrefix(rest, "%"); escaped {
			if err := size.add(1); err != nil {
				return err
			}
			format = after
			index--
			continue
		}
		var arg starlark.Value
		if field, keyed := strings.CutPrefix(rest, "("); keyed {
			key, after, closed := strings.Cut(field, ")")
			dict, mapping := argument.(starlark.Mapping)
			if !closed || !mapping {
				return nil
			}
			arg, found, _ = dict.Get(starlark.String(key))
			if !found {
				return nil
			}
			rest = after
		} else if index < len(args) {
			arg = args[index]
		}
		if arg == nil || rest == "" {
			return nil
		}
		switch rest[0] {
		case 's', 'r':
			if err := size.value(arg, rest[0] == 'r', 0); err != nil {
				return err
			}
		case 'd', 'i', 'o', 'x', 'X':
			if n, ok := arg.(starlark.Int); ok {
				bits := n.BigInt().BitLen()
				digits := (bits-1)*3/10 + 1
				if rest[0] == 'o' {
					digits = (bits + 2) / 3
				} else if rest[0] == 'x' || rest[0] == 'X' {
					digits = (bits + 3) / 4
				}
				if err := size.add(max(1, digits)); err != nil {
					return err
				}
			}
		}
		format = rest[1:]
	}
}

func (m *memoryBudget) checkFormat(format string, args starlark.Tuple, kwargs []starlark.Tuple) error {
	size := textSize{budget: m, operation: "format"}
	index := 0
	for {
		i := strings.IndexAny(format, "{}")
		if i < 0 {
			if err := size.add(len(format)); err != nil {
				return err
			}
			return m.reserve(size.bytes)
		}
		if err := size.add(i); err != nil {
			return err
		}
		if len(format) > i+1 && format[i] == format[i+1] {
			if err := size.add(1); err != nil {
				return err
			}
			format = format[i+2:]
			continue
		}
		if format[i] == '}' {
			return nil
		}
		field, rest, closed := strings.Cut(format[i+1:], "}")
		if !closed {
			return nil
		}
		name, conversion, explicit := strings.Cut(field, "!")
		// Starlark permits a colon followed by an empty format specifier.
		var spec string
		if explicit {
			conversion, spec, _ = strings.Cut(conversion, ":")
		} else {
			name, spec, _ = strings.Cut(name, ":")
			conversion = "s"
		}
		if spec != "" || (conversion != "r" && conversion != "s") {
			return nil
		}
		pos, positional := index, name == ""
		if name == "" {
			index++
		} else {
			pos, positional = formatIndex(name)
		}
		var arg starlark.Value
		switch {
		case positional:
			if pos < len(args) {
				arg = args[pos]
			}
		default:
			for _, kw := range kwargs {
				if string(kw[0].(starlark.String)) == name {
					arg = kw[1]
					break
				}
			}
		}
		if arg == nil {
			return nil
		}
		if err := size.value(arg, conversion == "r", 0); err != nil {
			return err
		}
		format = rest
	}
}

func formatIndex(name string) (int, bool) {
	// Match the interpreter's decimal field parser.
	index := 0
	for _, digit := range name {
		if digit < '0' || digit > '9' {
			return 0, false
		}
		index = index*10 + int(digit-'0')
		if index < 0 {
			return 0, false
		}
	}
	return index, true
}
