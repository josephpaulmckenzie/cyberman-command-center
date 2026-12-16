package main

import (
	"strings"
	"testing"
)

func TestPhotoButtonsChooseCamera(t *testing.T) {
	for _, want := range []string{
		`phonePhoto(false)">Rear photo`,
		`phonePhoto(true)">Front photo`,
		`body:{format:'json',front:!!front}`,
		`+'.jpg'`,
		`download="'+name+'"`,
		`Save photo (.jpg)`,
	} {
		if !strings.Contains(uiHTML, want) {
			t.Fatalf("uiHTML missing %q", want)
		}
	}
}
