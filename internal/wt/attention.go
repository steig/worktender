package wt

import (
	"fmt"
	"io"
	"text/tabwriter"

	"github.com/steig/worktender/internal/herdrapi"
	"github.com/steig/worktender/internal/reportstatus"
	"github.com/steig/worktender/internal/safetext"
)

// NeedsAttention reads the supplied repositories and keeps, in each, only the
// rows whose attention verdict is set — the same verdict `ls --json` carries,
// so this view and every consumer of that field agree on what needs a person.
//
// Every staffed pane is asked for its report, because the verdict is withheld
// on a row whose report nobody read.
func NeedsAttention(client *herdrapi.Client, roots []string, lookupReport func(paneID string) (Report, error)) ([]Repo, error) {
	repos, err := AllRows(client, roots)
	if err != nil {
		return nil, err
	}
	for i := range repos {
		WithPanes(client, repos[i].Rows)
		WithReports(repos[i].Rows, lookupReport)
		var kept []Row
		for _, row := range repos[i].Rows {
			if attention(row) != "" {
				kept = append(kept, row)
			}
		}
		repos[i].Rows = kept
	}
	return repos, nil
}

// RenderAttention writes one line per row NeedsAttention kept, under the
// repository it belongs to. A repository with nothing to show is left out, and
// when every one is, it says so: an empty pane reads the same as one that
// failed to draw.
//
// The worker's note is not printed. It is untrusted text, and the verdict plus
// the pull request is what a person needs to decide where to look.
func RenderAttention(w io.Writer, repos []Repo) error {
	tw := tabwriter.NewWriter(w, 0, 0, 2, ' ', 0)
	printed := 0
	for _, repo := range repos {
		if repo.Err == "" && len(repo.Rows) == 0 {
			continue
		}
		// An unreadable repository counts as printed, so it cannot end in a
		// claim that nothing needs anyone.
		printed++
		fmt.Fprintln(tw, safetext.Escape(repo.Root))
		if repo.Err != "" {
			fmt.Fprintf(tw, "  cannot be read: %s\n", safetext.Escape(repo.Err))
			continue
		}
		for _, row := range repo.Rows {
			verdict := attention(row)
			pr := ""
			if verdict == reportstatus.Done && row.Report.PR > 0 {
				pr = fmt.Sprintf("PR #%d", row.Report.PR)
			}
			fmt.Fprintf(tw, "  %s\t%s\t%s\n", safetext.Escape(row.Branch), verdict, pr)
		}
	}
	if err := tw.Flush(); err != nil {
		return err
	}

	switch {
	case printed > 0:
	case len(repos) == 0:
		fmt.Fprintln(w, noRepositories)
	case len(repos) == 1:
		fmt.Fprintln(w, "nothing needs you in "+safetext.Escape(repos[0].Root))
	default:
		fmt.Fprintf(w, "nothing needs you in %d repositories\n", len(repos))
	}
	return nil
}
