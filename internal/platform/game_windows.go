//go:build windows

package platform

import (
	"strings"
	"unsafe"

	"golang.org/x/sys/windows"
)

var procSHQueryUserNotificationState = shell32.NewProc("SHQueryUserNotificationState")

var gameExecutableNames = map[string]bool{
	"genshinimpact.exe":           true,
	"yuanshen.exe":                true,
	"starrail.exe":                true,
	"zenlesszonezero.exe":         true,
	"league of legends.exe":       true,
	"valorant-win64-shipping.exe": true,
	"cs2.exe":                     true,
	"dota2.exe":                   true,
	"tslgame.exe":                 true,
	"r5apex.exe":                  true,
	"r5apex_dx12.exe":             true,
	"eldenring.exe":               true,
	"sekiro.exe":                  true,
	"darksoulsiii.exe":            true,
	"armoredcore6.exe":            true,
	"cyberpunk2077.exe":           true,
	"gta5.exe":                    true,
	"rdr2.exe":                    true,
	"overwatch.exe":               true,
	"hearthstone.exe":             true,
	"wow.exe":                     true,
	"wowclassic.exe":              true,
	"destiny2.exe":                true,
	"rainbowsix.exe":              true,
	"rainbowsix_dx11.exe":         true,
	"rainbowsix_vulkan.exe":       true,
	"escapefromtarkov.exe":        true,
	"terraria.exe":                true,
	"stardew valley.exe":          true,
	"hades.exe":                   true,
	"hollow_knight.exe":           true,
	"factorio.exe":                true,
	"rimworldwin64.exe":           true,
	"civilizationvi.exe":          true,
	"civilizationvi_dx12.exe":     true,
	"minecraft.exe":               true,
	"minecraft.windows.exe":       true,
	"skyrimse.exe":                true,
	"fallout4.exe":                true,
	"fallout76.exe":               true,
	"bg3.exe":                     true,
	"bg3_dx11.exe":                true,
	"witcher3.exe":                true,
	"monsterhunterworld.exe":      true,
	"monsterhunterrise.exe":       true,
	"phasmophobia.exe":            true,
	"valheim.exe":                 true,
	"vrising.exe":                 true,
	"palworld-win64-shipping.exe": true,
	"pathofexile.exe":             true,
	"pathofexile2.exe":            true,
	"diabloiv.exe":                true,
}

// 已知游戏安装目录。只用来判断正在执行的游戏本体，不把 Steam/Epic/Riot
// 这类平台客户端本身当成游戏。
var gamePathMarkers = []string{
	"/steamapps/common/",
	"/steamapps/workshop/",
	"/gog games/",
	"/gog galaxy/games/",
	"/xboxgames/",
	"/wegameapps/",
	"/rail_apps/",
	"/epic games/",
	"/riot games/",
	"/ea games/",
}

var gamePathExclusions = []string{
	"/epic games/launcher/",
	"/epic games/epic online services/",
	"/riot games/riot client/",
	"/steamapps/common/steamvr/",
	"/steamapps/common/steamworks shared/",
}

func normalizeGamePath(path string) string {
	return strings.ToLower(strings.ReplaceAll(path, `\`, "/"))
}

// isGameProcess 判断一个进程是否符合游戏特征；独立出来便于单元测试。
func isGameProcess(exePath, processName string) bool {
	name := strings.ToLower(strings.TrimSpace(processName))
	if name == "" && exePath == "" {
		return false
	}
	if gameExecutableNames[name] {
		return true
	}
	if strings.HasSuffix(name, "-win64-shipping.exe") || strings.HasSuffix(name, "-win32-shipping.exe") {
		return true
	}
	path := normalizeGamePath(exePath)
	if path == "" {
		return false
	}
	for _, excluded := range gamePathExclusions {
		if strings.Contains(path, excluded) {
			return false
		}
	}
	for _, marker := range gamePathMarkers {
		if strings.Contains(path, marker) {
			return true
		}
	}
	return false
}

// fullScreenGameActive 通过 Windows 的 D3D 全屏通知状态识别没有命中进程名的游戏。
func fullScreenGameActive() bool {
	var state uint32
	hr, _, _ := procSHQueryUserNotificationState.Call(uintptr(unsafe.Pointer(&state)))
	if int32(uint32(hr)) < 0 {
		return false
	}
	return state == 3 // QUNS_RUNNING_D3D_FULL_SCREEN
}

// IsGameRunning 返回当前是否检测到正在运行的游戏进程。
func IsGameRunning() (bool, error) {
	if fullScreenGameActive() {
		return true, nil
	}
	snapshot, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return false, err
	}
	defer windows.CloseHandle(snapshot)

	var entry windows.ProcessEntry32
	entry.Size = uint32(unsafe.Sizeof(entry))
	for err = windows.Process32First(snapshot, &entry); err == nil; err = windows.Process32Next(snapshot, &entry) {
		name := windows.UTF16ToString(entry.ExeFile[:])
		exePath := ""
		if handle, openErr := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, entry.ProcessID); openErr == nil {
			buf := make([]uint16, 32768)
			size := uint32(len(buf))
			if windows.QueryFullProcessImageName(handle, 0, &buf[0], &size) == nil {
				exePath = windows.UTF16ToString(buf[:size])
			}
			_ = windows.CloseHandle(handle)
		}
		if isGameProcess(exePath, name) {
			return true, nil
		}
	}
	if err == windows.ERROR_NO_MORE_FILES {
		err = nil
	}
	return false, err
}
