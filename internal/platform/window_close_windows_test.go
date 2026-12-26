//go:build windows

package platform

import "testing"

func TestCloseWindowByTitleReturnsFalseForMissingWindow(t *testing.T) {
	if CloseWindowByTitle("wordling-test-window-does-not-exist") {
		t.Fatal("不存在标题的窗口不应被报告为关闭成功")
	}
}
