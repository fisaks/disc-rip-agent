// Package drives finds the optical drives of the computer and what is in them.
package drives

import (
	"encoding/xml"
	"os"
	"path/filepath"
	"strings"
)

// Drive is one optical drive.
type Drive struct {
	// ID is what VID sends back to eject it, e.g. "E:".
	ID      string `json:"id"`
	HasDisc bool   `json:"hasDisc"`
	// Label is the volume label of the disc.
	Label string `json:"label,omitempty"`
	// Title is the name a Blu-ray gives itself (BDMV/META/DL/bdmt_eng.xml), when it has one.
	Title string `json:"title,omitempty"`
}

// bluRayTitle reads the title of a Blu-ray from its metadata file. Discs without the file, and DVDs, have no title.
func bluRayTitle(root string) string {
	data, err := os.ReadFile(filepath.Join(root, "BDMV", "META", "DL", "bdmt_eng.xml"))
	if err != nil {
		return ""
	}
	return parseBluRayTitle(data)
}

// parseBluRayTitle takes the text of the first <di:name> element of the file.
func parseBluRayTitle(data []byte) string {
	decoder := xml.NewDecoder(strings.NewReader(string(data)))
	for {
		token, err := decoder.Token()
		if err != nil {
			return ""
		}
		start, ok := token.(xml.StartElement)
		if !ok || start.Name.Local != "name" {
			continue
		}
		var name string
		if decoder.DecodeElement(&name, &start) == nil {
			return strings.TrimSpace(name)
		}
		return ""
	}
}
