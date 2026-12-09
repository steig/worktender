package main

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/steig/worktender/internal/gitx"
	"github.com/steig/worktender/internal/herdrtest"
)

// attentionWorker is one linked worktree in attentionServer's fleet: the status
// herdr has for its agent, and what its pane carries as a report, if anything.
type attentionWorker struct {
	branch, agent string
	report        *report
}

// attentionServer fakes a herdr holding one workspace per worker, each with one
// pane, and answers pane.get with the worker's report as `report` stored it.
func attentionServer(t *testing.T, repo *herdrtest.Repo, workers []attentionWorker) *herdrtest.Server {
	t.Helper()

	server := herdrtest.NewServer(t)
	t.Setenv("HERDR_SOCKET_PATH", server.SocketPath)
	t.Setenv("HERDR_PLUGIN_STATE_DIR", t.TempDir())

	worktrees := []map[string]any{{"path": repo.Root, "label": "repo", "is_bare": false, "is_detached": false,
		"is_prunable": false, "is_linked_worktree": false, "branch": "main"}}
	var workspaces []map[string]any
	tokens := map[string]map[string]string{}
	for i, w := range workers {
		id := fmt.Sprintf("w%d", i+2)
		worktrees = append(worktrees, map[string]any{"path": repo.AddWorktree(fmt.Sprint("wt", i), fmt.Sprint("wt", i)),
			"label": id, "is_bare": false, "is_detached": false, "is_prunable": false, "is_linked_worktree": true,
			"branch": w.branch, "open_workspace_id": id})
		workspaces = append(workspaces, map[string]any{"workspace_id": id, "number": i + 2, "label": id,
			"focused": false, "pane_count": 1, "tab_count": 1, "active_tab_id": id + ":t1", "agent_status": w.agent})
		tokens[id+":p1"] = map[string]string{}
		if w.report != nil {
			tokens[id+":p1"] = stored(t, *w.report)
		}
	}
	server.HandleResult("worktree.list", map[string]any{"type": "worktree_list",
		"source":    map[string]any{"repo_key": "k", "repo_name": "repo", "repo_root": repo.Root, "source_checkout_path": repo.Root},
		"worktrees": worktrees})
	server.HandleResult("workspace.list", map[string]any{"type": "workspace_list", "workspaces": workspaces})
	server.Handle("pane.list", func(params map[string]any) (any, error) {
		id, _ := params["workspace_id"].(string)
		return map[string]any{"type": "pane_list", "panes": []map[string]any{{"pane_id": id + ":p1", "workspace_id": id}}}, nil
	})
	server.Handle("pane.get", func(params map[string]any) (any, error) {
		pane, _ := params["pane_id"].(string)
		return map[string]any{"type": "pane_info", "pane": map[string]any{"pane_id": pane, "workspace_id": "w",
			"tab_id": "t", "terminal_id": "term", "agent_status": "idle", "focused": false, "revision": 1,
			"tokens": tokens[pane]}}, nil
	})
	return server
}

// Each verdict on its own line, the quiet rows left out, and a branch name —
// which comes from an issue title anyone can write — escaped before it reaches
// the terminal the pane draws on.
func TestAttentionListsWhatNeedsAPerson(t *testing.T) {
	repo := herdrtest.NewRepo(t)
	attentionServer(t, repo, []attentionWorker{
		{branch: "reported-done", agent: "blocked", report: &report{status: "done", pr: 212, note: "x"}},
		{branch: "reported-blocked", agent: "idle", report: &report{status: "blocked", note: "x"}},
		{branch: "at-a-prompt", agent: "blocked"},
		{branch: "busy", agent: "working", report: &report{status: "planned", note: "x"}},
		{branch: "evil\x1b]0;pwned\x07", agent: "blocked"},
	})
	t.Setenv("HERDR_PLUGIN_CONTEXT_JSON", `{"workspace_cwd":"`+repo.Root+`"}`)
	// Left exported from some earlier pane; only --watch may follow it.
	t.Setenv(attentionRepoEnv, t.TempDir())

	var out strings.Builder
	if err := attentionCommand(nil, &out); err != nil {
		t.Fatalf("attention: %v\n%s", err, out.String())
	}
	got := out.String()

	lines := map[string][]string{}
	for line := range strings.SplitSeq(got, "\n") {
		if fields := strings.Fields(line); len(fields) > 1 {
			lines[fields[0]] = fields[1:]
		}
	}
	want := map[string]string{
		"reported-done":                "done PR #212",
		"reported-blocked":             "blocked",
		"at-a-prompt":                  "needs-you",
		`evil\u{001B}]0;pwned\u{0007}`: "needs-you",
	}
	for branch, w := range want {
		if strings.Join(lines[branch], " ") != w {
			t.Errorf("%s: got %q, want %q in:\n%s", branch, lines[branch], w, got)
		}
	}
	if len(lines) != len(want) {
		t.Errorf("want exactly %d rows, got:\n%s", len(want), got)
	}
	if strings.ContainsAny(got, "\x1b\x07") {
		t.Errorf("a control character reached the terminal:\n%q", got)
	}
}

func TestAttentionSaysWhenNothingNeedsAnyone(t *testing.T) {
	repo := herdrtest.NewRepo(t)
	attentionServer(t, repo, []attentionWorker{{branch: "busy", agent: "working"}})

	var out strings.Builder
	if err := attentionCommand([]string{"--repo", repo.Root}, &out); err != nil {
		t.Fatalf("attention: %v\n%s", err, out.String())
	}
	if want := "nothing needs you in "; !strings.HasPrefix(out.String(), want) {
		t.Errorf("got %q, want it to start %q", out.String(), want)
	}
}

// The pane's loop: each Enter is a fresh read of herdr, not a reprint, and both
// q and the end of input close it. The repository arrives the way the overlay
// action sends it, in the environment, with herdr's context naming somewhere
// else entirely.
func TestAttentionWatchListsAgainOnEnterAndQuits(t *testing.T) {
	for name, input := range map[string]string{"q": "\n\nq\n", "end of input": "\n\n"} {
		t.Run(name, func(t *testing.T) {
			repo := herdrtest.NewRepo(t)
			server := attentionServer(t, repo, []attentionWorker{{branch: "at-a-prompt", agent: "blocked"}})
			t.Setenv("HERDR_PLUGIN_CONTEXT_JSON", `{"workspace_cwd":"`+t.TempDir()+`"}`)
			t.Setenv(attentionRepoEnv, repo.Root)
			previous := attentionInput
			attentionInput = strings.NewReader(input)
			t.Cleanup(func() { attentionInput = previous })

			var out strings.Builder
			if err := attentionCommand([]string{"--watch"}, &out); err != nil {
				t.Fatalf("attention --watch: %v\n%s", err, out.String())
			}
			if n := strings.Count(out.String(), "at-a-prompt"); n != 3 {
				t.Errorf("listed %d times, want 3 (once, then once per Enter):\n%s", n, out.String())
			}
			reads := 0
			for _, call := range server.Calls() {
				if call.Method == "worktree.list" {
					reads++
				}
			}
			if reads != 3 {
				t.Errorf("asked herdr %d times, want 3: a refresh must read again", reads)
			}
		})
	}
}

// The action hands the repository to the pane through the environment, and
// opens an entrypoint the manifest declares — a misspelt one is an error herdr
// shows in a log nobody reads.
func TestAttentionOverlayOpensTheDeclaredPaneOnThisRepository(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the fake herdr is a shell script")
	}
	repo := herdrtest.NewRepo(t)
	attentionServer(t, repo, nil)
	t.Setenv("HERDR_PLUGIN_CONTEXT_JSON", `{"workspace_cwd":"`+repo.Root+`"}`)

	argv := filepath.Join(t.TempDir(), "argv")
	bin := filepath.Join(t.TempDir(), "herdr")
	script := "#!/bin/sh\nfor a in \"$@\"; do printf '%s\\n' \"$a\"; done > '" + argv + "'\n"
	if err := os.WriteFile(bin, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HERDR_BIN_PATH", bin)

	var out strings.Builder
	if err := attentionCommand([]string{"--overlay"}, &out); err != nil {
		t.Fatalf("attention --overlay: %v\n%s", err, out.String())
	}
	raw, err := os.ReadFile(argv)
	if err != nil {
		t.Fatalf("herdr was not run: %v", err)
	}
	got := strings.Join(strings.Split(strings.TrimSpace(string(raw)), "\n"), " ")
	want := "plugin pane open --plugin steig.worktender --entrypoint attention-pane --placement overlay --focus --env " +
		attentionRepoEnv + "=" + gitx.Resolve(repo.Root)
	if got != want {
		t.Errorf("herdr argv:\n got %s\nwant %s", got, want)
	}

	manifest, err := os.ReadFile("herdr-plugin.toml")
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{attentionPane, attentionPane + "-windows"} {
		if !strings.Contains(string(manifest), "[[panes]]\nid = \""+id+"\"\n") {
			t.Errorf("herdr-plugin.toml declares no [[panes]] entry %q", id)
		}
	}
}
