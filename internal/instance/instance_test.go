package instance

import "testing"

func TestNoInstanceKeepsTheOldNames(t *testing.T) {
	Name = ""
	if AppName() != "disc-rip-agent" || Protocol() != "vid-disc-agent" || ShortcutName() != "VID disc agent.lnk" || Title() != "VID disc agent" {
		t.Fatalf("names changed: %s %s %s %s", AppName(), Protocol(), ShortcutName(), Title())
	}
}

func TestInstanceNamesDiffer(t *testing.T) {
	Name = "dev"
	defer func() { Name = "" }()
	if AppName() != "disc-rip-agent-dev" || Protocol() != "vid-disc-agent-dev" || ShortcutName() != "VID disc agent (dev).lnk" || Title() != "VID disc agent (dev)" {
		t.Fatalf("instance names: %s %s %s %s", AppName(), Protocol(), ShortcutName(), Title())
	}
}
