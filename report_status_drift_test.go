package main

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/steig/worktender/internal/reportstatus"
)

// The report statuses have one owner, internal/reportstatus. Every other
// spelling of them drifts the day the set changes: a usage line that still
// lists the old set, a regex that drops a queued wake, a comparison that never
// matches again. This test is what makes the rule in CLAUDE.md fail loudly.

// notReportStatus is every literal outside the owner that merely shares a word
// with a report status, keyed by file and its source line with whitespace
// collapsed. A typed constant of another type needs no entry: its type already
// says it is a different thing.
var notReportStatus = map[string]string{
	`dagr.go: a.State = "done"`: "a dagr attempt state",
	`dagr.go: a.Outcome = &dagrOutcome{Result: "done", Evidence: dagrEvidence(gateEvidenceReported), Reason: r.note}`: "a dagr outcome result",
	`dagr.go: task.State = "done"`:                                     "a dagr task state",
	`dagr.go: task.State = "blocked"`:                                  "a dagr task state",
	`dagr.go: if task.State == "working" || task.State == "blocked" {`: "a dagr task state",
	`gatejson.go: gateOutcomeBlocked = "blocked"`:                      "a gate outcome",
	`main.go: blocked := fs.Bool("blocked", false, "keep only the worktrees herdr reports a blocked agent in")`: "a flag on herdr's agent status",
}

// statusAlternation catches a set spelled as a list, in a usage line or a
// regular expression, which no single-word check would.
var statusAlternation = regexp.MustCompile(`\b(?:planned|blocked|done)\|(?:planned|blocked|done)\b`)

func TestReportStatusesAreSpelledOnce(t *testing.T) {
	statuses := map[string]bool{}
	for _, s := range reportstatus.All {
		statuses[s] = true
	}
	owner := filepath.Join("internal", "reportstatus")

	var drift []string
	err := filepath.WalkDir(".", func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if path != "." && (strings.HasPrefix(d.Name(), ".") || d.Name() == "testdata" || path == owner) {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		src, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		fset := token.NewFileSet()
		file, err := parser.ParseFile(fset, path, src, 0)
		if err != nil {
			return err
		}
		lines := strings.Split(string(src), "\n")
		ast.Inspect(file, func(n ast.Node) bool {
			if spec, ok := n.(*ast.ValueSpec); ok && spec.Type != nil {
				if id, ok := spec.Type.(*ast.Ident); !ok || id.Name != "string" {
					return false
				}
			}
			lit, ok := n.(*ast.BasicLit)
			if !ok || lit.Kind != token.STRING {
				return true
			}
			v, err := strconv.Unquote(lit.Value)
			if err != nil || !(statuses[v] || statusAlternation.MatchString(v)) {
				return true
			}
			pos := fset.Position(lit.Pos())
			key := filepath.ToSlash(path) + ": " + strings.Join(strings.Fields(lines[pos.Line-1]), " ")
			if _, ok := notReportStatus[key]; !ok {
				drift = append(drift, pos.String()+": "+lit.Value)
			}
			return true
		})
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, d := range drift {
		t.Errorf("%s spells a report status; use internal/reportstatus, or list it in notReportStatus with what it is instead", d)
	}
}
