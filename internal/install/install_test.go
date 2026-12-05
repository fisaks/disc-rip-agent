package install

import (
	"os"
	"path/filepath"
	"testing"
)

var ok = func(string) error { return nil }

func TestRunWritesProgram(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "agent")
	exe, err := Installer{Dir: dir, Program: []byte("program"), Shortcut: ok, Protocol: ok}.Run()
	if err != nil {
		t.Fatal(err)
	}
	if want := filepath.Join(dir, ProgramName); exe != want {
		t.Fatalf("exe %q, want %q", exe, want)
	}
	if got, _ := os.ReadFile(exe); string(got) != "program" {
		t.Fatalf("program file holds %q", got)
	}
	if _, err := os.Stat(exe + ".new"); !os.IsNotExist(err) {
		t.Fatal("the temporary file is left")
	}
}

func TestRunReinstallReplacesTheProgram(t *testing.T) {
	dir := t.TempDir()
	for _, program := range []string{"one", "two"} {
		if _, err := (Installer{Dir: dir, Program: []byte(program), Shortcut: ok, Protocol: ok}).Run(); err != nil {
			t.Fatal(err)
		}
	}
	if got, _ := os.ReadFile(filepath.Join(dir, ProgramName)); string(got) != "two" {
		t.Fatalf("program file holds %q", got)
	}
}

func TestRunRegistersTheProtocolForTheInstalledProgram(t *testing.T) {
	dir := t.TempDir()
	var registered string
	exe, err := Installer{Dir: dir, Program: []byte("program"), Shortcut: ok, Protocol: func(exe string) error { registered = exe; return nil }}.Run()
	if err != nil {
		t.Fatal(err)
	}
	if registered != exe {
		t.Fatalf("registered %q, want %q", registered, exe)
	}
}
