//go:build windows

package main

import (
	"strings"
	"testing"
)

func TestUpdateInstallHelperScriptIsPresent(t *testing.T) {
	if !strings.Contains(updateInstallHelperScript, "Start-Process -FilePath $installer") {
		t.Fatal("helper script should launch the installer")
	}
	if !strings.Contains(updateInstallHelperScript, "WORDLING_UPDATE_WAIT_PET") {
		t.Fatal("helper script should wait for the pet process")
	}
	if !strings.Contains(updateInstallHelperScript, "WORDLING_UPDATE_WAIT_SETTINGS") {
		t.Fatal("helper script should wait for the settings process")
	}
}
