package assistant

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func writeSource(t *testing.T, dir, name, text string) string {
	t.Helper()
	path := filepath.Join(dir, name)
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func filesIn(t *testing.T, dir string) string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, entry := range entries {
		text, _ := os.ReadFile(filepath.Join(dir, entry.Name()))
		out = append(out, entry.Name()+"="+string(text))
	}
	return strings.Join(out, " ")
}

func TestAGlobalTriggerGetsCopiesOfItsFiles(t *testing.T) {
	f := newEventFixture(t)
	src := t.TempDir()
	list := writeSource(t, src, "list.txt", "one")
	script := writeSource(t, src, "a b.sh", "two")
	if err := os.Chmod(script, 0o755); err != nil {
		t.Fatal(err)
	}
	trigger := f.global(t, TriggerSpec{Event: "coder-news", Files: []string{list, script}})
	folder := f.svc.workdirs.TriggerFiles(trigger.ID).FolderPath()
	if got := filesIn(t, folder); got != "a b.sh=two list.txt=one" {
		t.Errorf("the folder holds %s", got)
	}
	if info, err := os.Stat(filepath.Join(folder, "a b.sh")); err != nil || info.Mode().Perm() != 0o755 {
		t.Errorf("a script lost its mode: %v, %v", info, err)
	}
	if err := os.Remove(list); err != nil {
		t.Fatal(err)
	}

	open, err := os.Open(filepath.Join(folder, "list.txt"))
	if err != nil {
		t.Fatal(err)
	}
	defer open.Close()
	next := writeSource(t, src, "other/list.txt", "three")
	_, changed, err := f.reactor.Edit(trigger.ID, "", TriggerSpec{Files: []string{next, writeSource(t, src, "new.txt", "four")}})
	if err != nil || changed != "trigger-files/list.txt, trigger-files/new.txt" {
		t.Errorf("the edit says %q, %v", changed, err)
	}
	if got := filesIn(t, folder); got != "a b.sh=two list.txt=three new.txt=four" {
		t.Errorf("after the edit the folder holds %s", got)
	}
	old := make([]byte, 8)
	if n, _ := open.Read(old); string(old[:n]) != "one" {
		t.Errorf("a run that had the old file open reads %q", old[:n])
	}
	if left, _ := filepath.Glob(filepath.Join(f.store.triggersDir(), "files-*")); len(left) != 0 {
		t.Errorf("staged files are left: %v", left)
	}
}

func TestAFileThatCannotBeCopiedLeavesNothing(t *testing.T) {
	f := newEventFixture(t)
	owner := f.create(t).ID
	src := t.TempDir()
	list := writeSource(t, src, "list.txt", "one")
	twin := writeSource(t, src, "other/list.txt", "two")
	missing := filepath.Join(src, "missing.txt")
	own := TriggerSpec{Owner: owner, Event: "coder-news", Task: "x"}
	global := TriggerSpec{Owner: GlobalOwner, Event: "coder-news", Task: "x", CoderID: "claude", CoderSet: true, Model: ModelCLI, ModelSet: true}
	refused := map[string]struct {
		spec  TriggerSpec
		files []string
		want  string
	}{
		"missing":   {global, []string{list, missing}, "The file " + missing + " does not exist."},
		"folder":    {global, []string{list, src}, src + " is a folder, --file takes a file."},
		"device":    {global, []string{"/dev/null"}, "/dev/null is not a regular file."},
		"twins":     {global, []string{list, twin}, "Two files are called list.txt. Each needs a name of its own."},
		"relative":  {global, []string{"list.txt"}, "The file list.txt needs an absolute path."},
		"assistant": {own, []string{list}, "Only a global trigger takes --file. This trigger belongs to an assistant and reads the assistant's own files."},
	}
	for name, r := range refused {
		r.spec.Files = r.files
		if _, err := f.reactor.Add(r.spec); err == nil || err.Error() != r.want {
			t.Errorf("%s: a new trigger is refused with %v", name, err)
		}
	}
	bad := global
	bad.Files, bad.Task = []string{list}, ""
	if _, err := f.reactor.Add(bad); err == nil {
		t.Error("a trigger without a task was made")
	}
	if entries, _ := os.ReadDir(f.store.triggersDir()); len(entries) != 0 || len(f.reactor.ListGlobal()) != 0 || len(f.reactor.List()) != 0 {
		t.Errorf("the refused triggers left %v", entries)
	}

	stands := f.global(t, TriggerSpec{Event: "coder-news", Files: []string{list}})
	folder := f.svc.workdirs.TriggerFiles(stands.ID).FolderPath()
	if err := os.Mkdir(filepath.Join(folder, "docs"), 0o700); err != nil {
		t.Fatal(err)
	}
	mine, err := f.reactor.Add(own)
	if err != nil {
		t.Fatal(err)
	}
	edits := map[string]struct {
		id    string
		files []string
		want  string
	}{
		"missing":   {stands.ID, []string{twin, missing}, "does not exist"},
		"folder":    {stands.ID, []string{twin, writeSource(t, src, "docs", "x")}, "trigger-files/docs of the trigger is a folder, a file cannot replace it."},
		"assistant": {mine.ID, []string{list}, "reads the assistant's own files"},
	}
	for name, e := range edits {
		if _, _, err := f.reactor.Edit(e.id, "", TriggerSpec{Task: "changed", Files: e.files}); err == nil || !strings.Contains(err.Error(), e.want) {
			t.Errorf("%s: the edit is refused with %v", name, err)
		}
		if trigger, _ := f.reactor.Get(e.id); trigger.Task == "changed" {
			t.Errorf("%s: the refused edit moved the task", name)
		}
	}
	if got := filesIn(t, folder); got != "docs= list.txt=one" {
		t.Errorf("the refused edits left %s", got)
	}
	if left, _ := filepath.Glob(filepath.Join(f.store.triggersDir(), "files-*")); len(left) != 0 {
		t.Errorf("staged files are left: %v", left)
	}
}

func TestStagedFilesOfACrashGoAtTheStart(t *testing.T) {
	f := newEventFixture(t)
	trigger := f.global(t, TriggerSpec{Event: "coder-news"})
	staged, err := f.store.stageFiles(TriggerSpec{Files: []string{writeSource(t, t.TempDir(), "list.txt", "one")}})
	if err != nil {
		t.Fatal(err)
	}
	f.store.SweepTriggerOrphans()
	if _, err := os.Stat(staged.dir); !os.IsNotExist(err) {
		t.Errorf("the staged files are still there: %v", err)
	}
	if !slices.ContainsFunc(f.reactor.ListGlobal(), func(s Trigger) bool { return s.ID == trigger.ID }) {
		t.Error("the trigger is gone")
	}
}
