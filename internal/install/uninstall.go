package install

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/fisaks/disc-rip-agent/internal/instance"
)

// Tool is a program the agent installed itself with a silent installer, in a folder of its own under the data folder. Its uninstaller runs
// before the folder is deleted, so that what the installer registered goes too.
type Tool struct {
	// Folder is the folder name under the data folder.
	Folder string
	// Uninstaller is the uninstaller's file name inside that folder.
	Uninstaller string
}

// Tools are the programs that bring an uninstaller. FFmpeg is a plain unzip and the language data plain files: deleting the folder is all.
var Tools = []Tool{
	{Folder: "makemkv", Uninstaller: "uninst.exe"},
	{Folder: "tesseract", Uninstaller: "tesseract-uninstall.exe"},
}

// Uninstaller holds what differs between Windows and a test: everything that touches the registry, the shortcuts or another program is given by the caller.
type Uninstaller struct {
	// Dir is the install folder (the program file).
	Dir string
	// Data is the data folder: the key that links this computer to VID, FFmpeg, MakeMKV, Tesseract and the language data.
	Data string
	// Temp is the folder of the rips, which may hold titles that are not converted yet.
	Temp string
	// RemoveData also deletes Data and Temp. Without it they are kept.
	RemoveData bool
	// Shortcuts removes the shortcuts the installer made (the Start Menu one, and the Startup-folder one of the first version) and returns the
	// ones it removed.
	Shortcuts func() ([]string, error)
	// Protocol removes the URL protocol. It reports whether there was one.
	Protocol func() (bool, error)
	// RunUninstaller runs a tool's uninstaller silently, in its folder, and returns when it is done.
	RunUninstaller func(uninstaller, dir string) error
	// Self is the program file that runs this uninstall, if any. Windows lets a running program be renamed but not deleted, so it is renamed to
	// `.old` and Cleanup deletes it after this process has ended.
	Self string
	// Cleanup is given the files that could not be deleted while this process ran, and removes them once it has ended. May be nil.
	Cleanup func(files []string)
	// Say receives one line for what was removed and what was left.
	Say func(string)
}

// Run removes the agent. A running agent holds its program file: nothing is changed then and the error says so.
func (u Uninstaller) Run() error {
	exe := filepath.Join(u.Dir, ProgramName)
	var later []string
	if exe == u.Self {
		old := exe + ".old"
		os.Remove(old)
		if err := os.Rename(exe, old); err != nil {
			return err
		}
		later = append(later, old)
		u.say("removed the program %s", exe)
	} else if err := os.Remove(exe); err == nil {
		u.say("removed the program %s", exe)
	} else if !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("%w: %v", ErrRunning, err)
	}
	leftovers := []string{ProgramName + ".new"}
	if exe != u.Self {
		leftovers = append(leftovers, ProgramName+".old")
	}
	for _, name := range leftovers {
		file := filepath.Join(u.Dir, name)
		if err := os.Remove(file); err == nil {
			u.say("removed %s", file)
		}
	}
	if len(later) > 0 && u.Cleanup != nil {
		defer func() { u.Cleanup(append(later, u.Dir)) }()
	}
	// Only the folder of the program, and only when nothing else is in it (the renamed program goes with Cleanup).
	if err := os.Remove(u.Dir); err == nil {
		u.say("removed the folder %s", u.Dir)
	}
	var problems []error
	links, err := u.Shortcuts()
	for _, link := range links {
		u.say("removed the shortcut %s", link)
	}
	if err != nil {
		problems = append(problems, fmt.Errorf("shortcuts: %w", err))
	}
	if removed, err := u.Protocol(); err != nil {
		problems = append(problems, fmt.Errorf("the %s:// address: %w", instance.Protocol(), err))
	} else if removed {
		u.say("removed the %s:// address", instance.Protocol())
	}
	if u.RemoveData {
		problems = append(problems, u.removeData()...)
	} else {
		u.say("kept %s (the link to VID, FFmpeg, MakeMKV, Tesseract) and %s (rips): run with --remove-data to delete them", u.Data, u.Temp)
	}
	return errors.Join(problems...)
}

func (u Uninstaller) removeData() []error {
	var problems []error
	u.say("the data folder %s is %s and the rips %s are %s", u.Data, size(u.Data), u.Temp, size(u.Temp))
	for _, tool := range Tools {
		dir := filepath.Join(u.Data, tool.Folder)
		uninstaller := filepath.Join(dir, tool.Uninstaller)
		if _, err := os.Stat(uninstaller); err != nil {
			continue
		}
		if err := u.RunUninstaller(uninstaller, dir); err != nil {
			// The folder goes anyway: what the program registered stays, which is said.
			problems = append(problems, fmt.Errorf("%s: %w (its folder is deleted anyway)", tool.Folder, err))
		} else {
			u.say("uninstalled %s", tool.Folder)
		}
	}
	for _, dir := range []string{u.Data, u.Temp} {
		if err := os.RemoveAll(dir); err != nil {
			problems = append(problems, err)
		} else {
			u.say("removed %s", dir)
		}
	}
	u.say("the key is gone: revoke this agent in VID, or it stays in the list as offline")
	return problems
}

func (u Uninstaller) say(format string, args ...any) {
	u.Say(fmt.Sprintf(format, args...))
}

// size describes the content of a folder for the line that says what --remove-data deletes.
func size(dir string) string {
	var total int64
	filepath.WalkDir(dir, func(_ string, entry fs.DirEntry, err error) error {
		if err == nil && !entry.IsDir() {
			if info, err := entry.Info(); err == nil {
				total += info.Size()
			}
		}
		return nil
	})
	return fmt.Sprintf("%.1f MB", float64(total)/1e6)
}
