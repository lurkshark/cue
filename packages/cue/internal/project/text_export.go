package project

import (
	"errors"
	"fmt"
	"io"
	"strings"
)

const textExportPrefix = "<!-- cue-export revision "

var ErrStaleExport = errors.New("exported text no longer matches the current document")

func (r ExportResult) writeText(path, ref, format, version, body string) (ExportResult, error) {
	return r.write(path, format, ref, "", func(out io.Writer) error {
		if _, err := fmt.Fprintf(out, "%s%s %s %s %s -->\n", textExportPrefix, r.Revision, r.Project, ref, textExportVersion(version)); err != nil {
			return err
		}
		_, err := io.WriteString(out, body)
		return err
	})
}

func textExportVersion(version string) string {
	if version == "" {
		return "-"
	}
	return version
}

func (r *ChangeRun) checkTextExport(text, ref, version string, changed bool) (string, error) {
	header, guarded := strings.CutPrefix(text, textExportPrefix)
	if !guarded {
		return text, nil
	}
	line, body, found := strings.Cut(header, "\n")
	fields := strings.Fields(line)
	if !found || len(fields) != 5 || fields[1] != r.base.Project || fields[2] != ref ||
		fields[3] != textExportVersion(version) || fields[4] != "-->" || changed {
		return "", sceneProblem(ErrStaleExport, ref, "export the current document and reapply your edits to it")
	}
	return body, nil
}
