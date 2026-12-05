// Package instance holds the names that tell one install of the agent from another, so that agents of different VIDs (a development one and
// a production one) can be installed on the same computer. The instance is set at build time (-X .../internal/instance.Name=dev) in both the
// agent and the installer. An empty instance has the names the agent always had.
package instance

// Name is the instance, empty when the build has none.
var Name string

func suffixed(base string) string {
	if Name == "" {
		return base
	}
	return base + "-" + Name
}

// AppName names the install folder, the data folder, the rips folder and the single-agent mutex.
func AppName() string { return suffixed("disc-rip-agent") }

// Protocol is the scheme of the address that starts the agent (`vid-disc-agent://start`). VID's Rip page links to it.
func Protocol() string { return suffixed("vid-disc-agent") }

// ShortcutName is the file name of the Start Menu shortcut.
func ShortcutName() string {
	if Name == "" {
		return "VID disc agent.lnk"
	}
	return "VID disc agent (" + Name + ").lnk"
}

// Title is the name the user sees.
func Title() string {
	if Name == "" {
		return "VID disc agent"
	}
	return "VID disc agent (" + Name + ")"
}
