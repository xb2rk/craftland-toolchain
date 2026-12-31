package compiler

import (
	"cmp"
	"fmt"
	"io"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

type previewDiagnostic struct {
	file, code, detail string
	line, column       int
}

type previewDiagnostics struct{ issues []previewDiagnostic }

var previewLocation = regexp.MustCompile(`(?:^|:)(\./Assets/[^:\r\n]+\.(?:fcg|fcc|fcgt)):(\d+):(\d+)(?::|$)`)

func newPreviewDiagnostics(raw map[string]bool) *previewDiagnostics {
	report := &previewDiagnostics{}
	for item := range raw {
		file, message, found := strings.Cut(item, ":")
		ext := path.Ext(file)
		if !found || ext != ".fcg" && ext != ".fcc" && ext != ".fcgt" {
			file, message = "", item
		}
		var d previewDiagnostic
		d.file = file
		if m := previewLocation.FindStringSubmatchIndex(message); m != nil {
			d.file = strings.TrimPrefix(message[m[2]:m[3]], "./Assets/")
			d.line, _ = strconv.Atoi(message[m[4]:m[5]])
			d.column, _ = strconv.Atoi(message[m[6]:m[7]])
			message = strings.Trim(strings.TrimSuffix(message[:m[0]], ":")+":"+message[m[1]:], ":")
		}
		d.code, d.detail, found = strings.Cut(message, ":")
		if !found && d.code != "parse" && d.line == 0 {
			d.code, d.detail = "unresolved", message
		}
		report.issues = append(report.issues, d)
	}
	slices.SortFunc(report.issues, func(a, b previewDiagnostic) int {
		return cmp.Or(cmp.Compare(diagnosticPriority(a.code), diagnosticPriority(b.code)),
			cmp.Compare(a.file, b.file), cmp.Compare(a.line, b.line), cmp.Compare(a.column, b.column),
			cmp.Compare(a.code, b.code), cmp.Compare(a.detail, b.detail))
	})
	return report
}

func diagnosticPriority(code string) int {
	switch code {
	case "parse", "unresolved-type", "unproved import", "unproved relative import":
		return 0
	default:
		return 1
	}
}

func (d *previewDiagnostics) Error() string {
	return fmt.Sprintf("%d unresolved diagnostics", len(d.issues))
}

func (d *previewDiagnostics) write(w io.Writer, boundary string) {
	for _, issue := range d.issues {
		message := issue.code
		switch issue.code {
		case "unresolved-type":
			message = "Cannot resolve type"
		case "parse":
			message = "Unable to parse source"
		case "assignment-value":
			message = "Cannot bind assignment value"
		case "local-value":
			message = "Cannot bind local initializer"
		case "unbound-call-statement":
			message = "Cannot resolve call"
		}
		if issue.detail != "" {
			message += ": " + issue.detail
		}
		if issue.line > 0 {
			message += fmt.Sprintf("\n\t./Assets/%s:%d:%d", issue.file, issue.line, issue.column)
		} else if issue.file != "" {
			message += "\n\t./Assets/" + issue.file
		}
		fmt.Fprintln(w, "[Phase 3.10 "+issue.code+"] "+message)
		if boundary != "" {
			fmt.Fprintln(w, boundary)
		}
	}
}
