package main

import "testing"

// 测试进程里没有主窗口：findOwnWindow 必须返回 0，unblurMainWindow 安静地什么都不做。
// 即使真有 timer.exe 开着同名窗口（集成测试机上很常见），也不能认成自己的。
func TestUnblurMainWindowWithoutOwnWindow(t *testing.T) {
	if hwnd := findOwnWindow(mainWindowTitle); hwnd != 0 {
		t.Errorf("测试进程里不该找到自己的主窗口，实际拿到 hwnd=%#x", hwnd)
	}
	if hwnd := findOwnWindow("这个标题肯定不存在-" + t.Name()); hwnd != 0 {
		t.Errorf("不存在的标题不该找到窗口，实际拿到 hwnd=%#x", hwnd)
	}

	// hwnd=0 的两个底层调用也必须是空操作，不能碰到桌面窗口
	setWindowAccent(0, accentDisabled)
	clearWindowBackgroundBrush(0)
	unblurMainWindow()
}
