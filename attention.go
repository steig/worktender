package main

import (
	"bufio"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"runtime"
	"strings"

	"github.com/steig/worktender/internal/herdrapi"
	"github.com/steig/worktender/internal/safetext"
	"github.com/steig/worktender/internal/wt"
)

const attentionUsage = "usage: worktender attention [--repo <path> | --all-repos] [--watch | --overlay]"

// attentionRepoEnv carries the repository from the action into the pane it
// opens. A pane's command is a fixed array in the manifest, so an environment
// variable set by `herdr plugin pane open --env` is the only argument surface
// it has. --cwd is not one: the pane's relative ./bin path resolves against it.
const attentionRepoEnv = "WORKTENDER_ATTENTION_REPO"

// attentionPane is the [[panes]] entry --overlay opens. The manifest declares a
// windows twin, because the two platforms need different commands.
const attentionPane = "attention-pane"

// attentionInput is what --watch reads keystrokes from; a var so the suite can
// drive the loop.
var attentionInput io.Reader = os.Stdin

// attentionCommand lists the worktrees whose worker needs a person: it said it
// is done or blocked, or herdr has it stopped at a prompt.
func attentionCommand(args []string, out io.Writer) error {
	fs := flag.NewFlagSet("attention", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	repo := fs.String("repo", "", "the repository to read; default is herdr's invocation context, then the working directory")
	allRepos := fs.Bool("all-repos", false, "read every repository herdr has a worktree workspace for")
	watch := fs.Bool("watch", false, "after listing, wait: Enter lists again, q or end of input exits")
	overlay := fs.Bool("overlay", false, "open the --watch view in a herdr overlay pane")

	if err := fs.Parse(args); err != nil {
		return usagef("%v; %s", err, attentionUsage)
	}
	if fs.NArg() > 0 {
		return usagef("unexpected argument %q; %s", fs.Arg(0), attentionUsage)
	}
	if *watch && *overlay {
		return usagef("--watch and --overlay cannot be combined: the overlay is the watch, in a pane; %s", attentionUsage)
	}
	if *allRepos && (*repo != "" || *overlay) {
		return usagef("--all-repos cannot be combined with --repo or --overlay; %s", attentionUsage)
	}
	// Only the pane reads it: the pane runs --watch, and a value left exported
	// in a shell must not quietly point a plain listing somewhere else.
	if *repo == "" && *watch {
		*repo = os.Getenv(attentionRepoEnv)
	}

	// herdr is required throughout: every verdict is a question about an agent
	// in a pane, and with no herdr "nothing needs you" would be a guess.
	var client *herdrapi.Client
	var roots []string
	var err error
	switch {
	case *allRepos:
		if client, err = dialHerdrIfPresent(herdrRequired); err != nil {
			return err
		}
		if roots, err = openRepositories(client); err != nil {
			return fmt.Errorf("list workspaces: %w", err)
		}
	default:
		var s *session
		if *repo != "" {
			s, err = newSessionIn(*repo, herdrRequired)
		} else {
			s, err = newSession(true, herdrRequired)
		}
		if err != nil {
			return err
		}
		client, roots = s.client, []string{s.root}
	}

	if *overlay {
		return openAttentionPane(roots[0], out)
	}

	list := func() error {
		repos, err := wt.NeedsAttention(client, roots, reportsVia(client))
		if err != nil {
			return err
		}
		return wt.RenderAttention(out, repos)
	}
	if !*watch {
		return list()
	}

	// Cooked mode, line at a time: the terminal does the editing and this reads
	// whole lines, so there is no raw-mode handling to get wrong per platform.
	in := bufio.NewReader(attentionInput)
	for {
		// A failed refresh is printed rather than returned: returning ends the
		// process, and herdr tears the pane down with the reason in it.
		if err := list(); err != nil {
			fmt.Fprintln(out, "cannot list: "+safetext.Escape(err.Error()))
		}
		fmt.Fprint(out, "\nEnter lists again, q quits: ")
		line, err := in.ReadString('\n')
		if errors.Is(err, io.EOF) || strings.TrimSpace(line) == "q" {
			fmt.Fprintln(out)
			return nil
		}
		if err != nil {
			return err
		}
		fmt.Fprintln(out)
	}
}

// openAttentionPane asks herdr to open the watching view over the current pane.
// herdr tears the pane down when the view exits and puts focus back.
func openAttentionPane(root string, out io.Writer) error {
	// HERDR_BIN_PATH is the herdr that invoked this action, which a PATH
	// lookup may not find.
	bin := os.Getenv("HERDR_BIN_PATH")
	if bin == "" {
		bin = "herdr"
	}
	pane := attentionPane
	if runtime.GOOS == "windows" {
		pane += "-windows"
	}
	// tokenSource is this plugin's id: herdr files metadata under the plugin
	// that wrote it.
	cmd := exec.Command(bin, "plugin", "pane", "open", "--plugin", tokenSource, "--entrypoint", pane,
		"--placement", "overlay", "--focus", "--env", attentionRepoEnv+"="+root)
	cmd.Stdout, cmd.Stderr = out, out
	if err := cmd.Run(); err != nil {
		return withCode(exitEnvironment, fmt.Errorf("open the attention pane: %w", err))
	}
	return nil
}
