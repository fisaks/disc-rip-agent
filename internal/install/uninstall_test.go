package install

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type uninstallRun struct {
	u         Uninstaller
	said      []string
	ran       []string
	protocols int
}

// setup makes an install folder with the program, a data folder with a tool that has an uninstaller, and a rips folder.
func setup(t *testing.T, removeData bool) *uninstallRun {
	root := t.TempDir()
	r := &uninstallRun{}
	r.u = Uninstaller{
		Dir:        filepath.Join(root, "local"),
		Data:       filepath.Join(root, "data"),
		Temp:       filepath.Join(root, "cache"),
		RemoveData: removeData,
		Shortcuts:  func() ([]string, error) { return []string{"menu.lnk"}, nil },
		Protocol:   func() (bool, error) { r.protocols++; return true, nil },
		RunUninstaller: func(uninstaller, dir string) error {
			r.ran = append(r.ran, uninstaller)
			return nil
		},
		Say: func(line string) { r.said = append(r.said, line) },
	}
	for _, file := range []string{
		filepath.Join(r.u.Dir, ProgramName), filepath.Join(r.u.Dir, ProgramName+".old"),
		filepath.Join(r.u.Data, "agent.key"), filepath.Join(r.u.Data, "makemkv", "uninst.exe"), filepath.Join(r.u.Data, "ffmpeg", "ffmpeg.exe"),
		filepath.Join(r.u.Temp, "rips", "manifest.json"),
	} {
		os.MkdirAll(filepath.Dir(file), 0o755)
		os.WriteFile(file, []byte("x"), 0o644)
	}
	return r
}

func exists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

func TestUninstallKeepsTheDataByDefault(t *testing.T) {
	r := setup(t, false)
	if err := r.u.Run(); err != nil {
		t.Fatal(err)
	}
	if exists(r.u.Dir) {
		t.Fatal("the install folder is left")
	}
	if r.protocols != 1 || len(r.ran) != 0 {
		t.Fatalf("protocol removed %d times, uninstallers run %v", r.protocols, r.ran)
	}
	if !exists(filepath.Join(r.u.Data, "agent.key")) || !exists(filepath.Join(r.u.Temp, "rips", "manifest.json")) {
		t.Fatal("the data or the rips are gone")
	}
	if !strings.Contains(strings.Join(r.said, "\n"), "--remove-data") {
		t.Fatalf("it does not say how to remove the data: %v", r.said)
	}
}

func TestUninstallRemoveDataRunsTheUninstallersFirst(t *testing.T) {
	r := setup(t, true)
	r.u.RunUninstaller = func(uninstaller, dir string) error {
		if !exists(uninstaller) {
			t.Fatal("the folder was deleted before its uninstaller ran")
		}
		r.ran = append(r.ran, uninstaller)
		return nil
	}
	if err := r.u.Run(); err != nil {
		t.Fatal(err)
	}
	if len(r.ran) != 1 || filepath.Base(r.ran[0]) != "uninst.exe" {
		t.Fatalf("uninstallers run: %v", r.ran)
	}
	if exists(r.u.Data) || exists(r.u.Temp) {
		t.Fatal("the data or the rips are left")
	}
}

func TestUninstallFailedUninstallerStillDeletesTheFolder(t *testing.T) {
	r := setup(t, true)
	r.u.RunUninstaller = func(string, string) error { return errors.New("boom") }
	err := r.u.Run()
	if err == nil || !strings.Contains(err.Error(), "boom") {
		t.Fatalf("error %v", err)
	}
	if exists(r.u.Data) {
		t.Fatal("the data is left")
	}
}

func TestUninstallRunningAgentChangesNothing(t *testing.T) {
	r := setup(t, true)
	// A file that cannot be removed stands for the program of a running agent: a folder with something in it does the same.
	exe := filepath.Join(r.u.Dir, ProgramName)
	os.Remove(exe)
	os.Mkdir(exe, 0o755)
	os.WriteFile(filepath.Join(exe, "held"), []byte("x"), 0o644)
	if err := r.u.Run(); !errors.Is(err, ErrRunning) {
		t.Fatalf("error %v", err)
	}
	if r.protocols != 0 || !exists(filepath.Join(r.u.Data, "agent.key")) {
		t.Fatal("something was changed")
	}
}

func TestUninstallOfTheRunningProgramRenamesItAndCleansUpLater(t *testing.T) {
	r := setup(t, false)
	exe := filepath.Join(r.u.Dir, ProgramName)
	r.u.Self = exe
	var later []string
	r.u.Cleanup = func(files []string) { later = files }
	if err := r.u.Run(); err != nil {
		t.Fatal(err)
	}
	if exists(exe) || !exists(exe+".old") {
		t.Fatal("the running program should be renamed to .old")
	}
	if len(later) != 2 || later[0] != exe+".old" || later[1] != r.u.Dir {
		t.Fatalf("cleanup got %v", later)
	}
}
