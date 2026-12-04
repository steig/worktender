package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/steig/worktender/internal/herdrtest"
	"github.com/steig/worktender/internal/roles"
)

// siblingRepo makes a root holding one main checkout and, beside it, a hand-made
// worktree on branch: the layout herdr never hears of.
func siblingRepo(t *testing.T, branch string) (root string, other *herdrtest.Repo, sibling string) {
	t.Helper()
	root = t.TempDir()
	if resolved, err := filepath.EvalSymlinks(root); err == nil {
		root = resolved
	}
	other = herdrtest.NewRepo(t)
	main := filepath.Join(root, "house")
	other.Git("clone", "-q", other.Root, main)
	sibling = filepath.Join(root, "house-"+branch)
	other.GitIn(main, "worktree", "add", "-q", "-b", branch, sibling)
	return root, other, sibling
}

func capAt(t *testing.T, max int, root string) {
	t.Helper()
	config, err := json.Marshal(map[string]any{"max_open": max, "open_roots": []string{root}})
	if err != nil {
		t.Fatal(err)
	}
	writeRoles(t, string(config))
}

func TestStartRefusesAtTheWIPCap(t *testing.T) {
	repo := herdrtest.NewRepo(t)
	server := fakeStart(t, repo, "w9", "w9:p1", "working")
	herdrtest.FakeGh(t, `echo '{"number":42,"title":"Do it","labels":[]}'`)
	root, other, sibling := siblingRepo(t, "by-hand")
	// A second one, detached, and a plain directory that is not a repository.
	detached := filepath.Join(root, "house-detached")
	other.GitIn(filepath.Join(root, "house"), "worktree", "add", "-q", "--detach", detached)
	herdrtest.WriteFile(t, filepath.Join(root, "notes", "x"), "x")
	capAt(t, 2, root)

	var out strings.Builder
	err := startCommand([]string{"42", "--repo", repo.Root}, &out)
	if got := exitCode(err); got != exitNeedsHuman {
		t.Fatalf("exit %d (%v), want exitNeedsHuman", got, err)
	}
	for _, want := range []string{"2 worktrees open and max_open is 2", sibling + " (by-hand)", detached + " (detached)"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("refusal %q does not say %q", err, want)
		}
	}
	if got := createdBranches(server); len(got) != 0 {
		t.Errorf("a refused start created %v", got)
	}
	if got := repo.Git("branch", "--format=%(refname:short)"); got != "main" {
		t.Errorf("branches after a refused start: %q", got)
	}
}

func TestStartRunsBelowTheWIPCapAndWithNone(t *testing.T) {
	root, _, _ := siblingRepo(t, "by-hand")
	for _, max := range []int{0, 2} {
		t.Run(fmt.Sprint(max), func(t *testing.T) {
			repo := herdrtest.NewRepo(t)
			server := fakeStart(t, repo, "w9", "w9:p1", "working")
			herdrtest.FakeGh(t, `echo '{"number":42,"title":"Do it","labels":[]}'`)
			capAt(t, max, root)

			var out strings.Builder
			if err := startCommand([]string{"42", "--repo", repo.Root}, &out); err != nil {
				t.Fatalf("start: %v\n%s", err, out.String())
			}
			if got := createdBranches(server); len(got) != 1 {
				t.Errorf("created %v, want one worktree", got)
			}
		})
	}
}

// A root that cannot be read would count as empty, and an empty count lets
// every start through.
func TestStartFailsWhenAnOpenRootCannotBeRead(t *testing.T) {
	repo := herdrtest.NewRepo(t)
	server := fakeStart(t, repo, "w9", "w9:p1", "working")
	herdrtest.FakeGh(t, `echo '{"number":42,"title":"Do it","labels":[]}'`)
	capAt(t, 5, filepath.Join(t.TempDir(), "gone"))

	err := startCommand([]string{"42", "--repo", repo.Root}, &strings.Builder{})
	if exitCode(err) != exitEnvironment || !strings.Contains(err.Error(), "open_roots") {
		t.Errorf("exit %d (%v), want exitEnvironment naming open_roots", exitCode(err), err)
	}
	if got := createdBranches(server); len(got) != 0 {
		t.Errorf("created %v", got)
	}
}

// A sibling whose main checkout was deleted makes git exit 128 until somebody
// removes it, so it asks for a person and factory stops there.
func TestAWorktreeGitCannotListRefusesForAHuman(t *testing.T) {
	repo := herdrtest.NewRepo(t)
	server, _ := factoryFleet(t, repo, nil, []queued{{5, "Five", nil}, {6, "Six", nil}})
	root, _, sibling := siblingRepo(t, "orphan")
	if err := os.RemoveAll(filepath.Join(root, "house")); err != nil {
		t.Fatal(err)
	}
	capAt(t, 5, root)

	var out strings.Builder
	err := factoryCommand([]string{"--max", "2"}, &out)
	if got := exitCode(err); got != exitNeedsHuman {
		t.Fatalf("exit %d (%v), want exitNeedsHuman\n%s", got, err, out.String())
	}
	for _, want := range []string{sibling + "; remove or repair it", "fatal: gitfile does not point to a valid repository"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("refusal %q does not say %q", err, want)
		}
	}
	if strings.Contains(out.String(), "#6") {
		t.Errorf("the pass should stop at #5:\n%s", out.String())
	}
	if got := createdBranches(server); len(got) != 0 {
		t.Errorf("created %v", got)
	}
}

func TestFactoryStopsAtTheFirstStartTheCapRefuses(t *testing.T) {
	repo := herdrtest.NewRepo(t)
	server, _ := factoryFleet(t, repo, nil, []queued{{5, "Five", nil}, {6, "Six", nil}})
	root, _, _ := siblingRepo(t, "by-hand")
	capAt(t, 1, root)

	var out strings.Builder
	err := factoryCommand([]string{"--max", "2"}, &out)
	if got := exitCode(err); got != exitNeedsHuman {
		t.Fatalf("exit %d (%v), want exitNeedsHuman\n%s", got, err, out.String())
	}
	if !strings.Contains(out.String(), "skipped #5: WIP cap") || strings.Contains(out.String(), "#6") {
		t.Errorf("the pass should report #5 and stop:\n%s", out.String())
	}
	if got := createdBranches(server); len(got) != 0 {
		t.Errorf("created %v", got)
	}
	if got := claims(repo); len(got) != 0 {
		t.Errorf("claims left behind: %v", got)
	}
}

func TestDoctorCountsOpenWorktreesAgainstTheCap(t *testing.T) {
	root, _, _ := siblingRepo(t, "by-hand")
	for max, want := range map[int]state{1: stateWarn, 3: stateOK} {
		capAt(t, max, root)
		server := fakeSession(t, herdrtest.NewRepo(t))
		server.HandleResult("workspace.list", map[string]any{"type": "workspace_list", "workspaces": []any{}})
		var out strings.Builder
		if err := doctorCommand(nil, &out); err != nil {
			t.Fatalf("doctor: %v\n%s", err, out.String())
		}
		var line []string
		for l := range strings.SplitSeq(out.String(), "\n") {
			if strings.HasPrefix(l, "wip ") {
				line = strings.Fields(l)
			}
		}
		if got := strings.Join(line[:min(len(line), 5)], " "); got != fmt.Sprintf("wip 1 of %d %v", max, want) {
			t.Errorf("max_open %d: wip line %q\n%s", max, got, out.String())
		}
	}
}

func TestConfigRefusesACapItCannotCount(t *testing.T) {
	for config, want := range map[string]string{
		`{"max_open": 3}`:                         "max_open needs open_roots",
		`{"max_open": -1}`:                        "below 0",
		`{"max_open": 3, "open_roots": ["home"]}`: "open_roots[0]",
	} {
		if _, err := roles.Parse("config.json", []byte(config)); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v, want an error naming %q", config, err, want)
		}
	}
}
