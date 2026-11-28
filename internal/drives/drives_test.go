package drives

import "testing"

func TestParseBluRayTitle(t *testing.T) {
	data := []byte(`<?xml version="1.0" encoding="UTF-8"?>
<disclib xmlns="urn:BDA:bdmv;disclib" xmlns:di="urn:BDA:bdmv;discinfo">
 <di:discinfo><di:title><di:name>  The Movie  </di:name><di:numSets>1</di:numSets></di:title></di:discinfo>
</disclib>`)
	if got := parseBluRayTitle(data); got != "The Movie" {
		t.Fatalf("got %q", got)
	}
	if got := parseBluRayTitle([]byte("not xml")); got != "" {
		t.Fatalf("got %q", got)
	}
}
