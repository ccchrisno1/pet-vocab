//go:build windows

package main

import (
	"strings"
	"testing"
)

func TestInstallerHelperScript(t *testing.T) {
	if !strings.Contains(helperScript, "Start-Process -FilePath $installer") {
		t.Fatal("helperScript should launch the installer")
	}
	for _, name := range []string{"WORDLING_PET_PID", "WORDLING_SETTINGS_PID", "WORDLING_INSTALLER"} {
		if !strings.Contains(helperScript, name) {
			t.Fatalf("helperScript should reference %s", name)
		}
	}
}
