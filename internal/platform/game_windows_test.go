//go:build windows

package platform

import "testing"

func TestIsGameProcess(t *testing.T) {
	cases := []struct {
		name string
		path string
		exe  string
		want bool
	}{
		{"steam game path", `C:\Program Files (x86)\Steam\steamapps\common\Hades\Hades.exe`, "Hades.exe", true},
		{"steam launcher", `C:\Program Files (x86)\Steam\steam.exe`, "steam.exe", false},
		{"epic game", `C:\Program Files\Epic Games\AlanWake2\AlanWake2.exe`, "AlanWake2.exe", true},
		{"epic launcher", `C:\Program Files\Epic Games\Launcher\Portal\Binaries\Win64\EpicGamesLauncher.exe`, "EpicGamesLauncher.exe", false},
		{"riot game", `C:\Riot Games\League of Legends\Game\League of Legends.exe`, "League of Legends.exe", true},
		{"riot client", `C:\Riot Games\Riot Client\RiotClientServices.exe`, "RiotClientServices.exe", false},
		{"unreal shipping build", `D:\Games\MyGame\Binaries\Win64\MyGame-Win64-Shipping.exe`, "MyGame-Win64-Shipping.exe", true},
		{"known game name", `D:\OtherPlace\GenshinImpact.exe`, "GenshinImpact.exe", true},
		{"ordinary app", `C:\Windows\System32\notepad.exe`, "notepad.exe", false},
		{"empty", "", "", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := isGameProcess(tc.path, tc.exe); got != tc.want {
				t.Fatalf("isGameProcess(%q, %q) = %v, want %v", tc.path, tc.exe, got, tc.want)
			}
		})
	}
}
