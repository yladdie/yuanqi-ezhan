//go:build windows

package main

import "testing"

// 回归测试：单实例互斥体的 ERROR_ALREADY_EXISTS 判断。
// 同一进程内第一次调 ensureSingleInstance 必须是第一个实例（true），
// 第二次调必须认出已有实例（false）。v5/v6 的旧写法在这里会失败：
// 第二次调用读到的 last-error 不是 183，于是返回 true。
//
// 注意：第二次调用会走“找已有窗口并带到前台”的分支；测试机上如果
// 正好跑着本程序的正式版，那个窗口会被带到前台一次，测试本身
// 不受影响（返回值只取决于互斥体）。
func TestEnsureSingleInstanceSecondCallExits(t *testing.T) {
	if !ensureSingleInstance() {
		t.Fatal("第一次调用 ensureSingleInstance 应返回 true（本进程是第一个实例）")
	}
	if ensureSingleInstance() {
		t.Fatal("第二次调用 ensureSingleInstance 应返回 false（已有实例在跑）")
	}
}

// 回归测试：主窗口匹配必须是“类名 webview + 标题 appTitle”双重匹配。
// 托盘 helper 窗口（类名 EzhanTray）即使标题相同也不能被认成主窗口，
// 否则第二个实例会把前台带到 0x0 不可见窗口上，什么都弹不出来。
func TestMatchMainWindow(t *testing.T) {
	cases := []struct {
		cls, title string
		want       bool
	}{
		{"webview", appTitle, true},
		{"webview", "别的标题", false},
		{"webview", "", false},
		{"EzhanTray", appTitle, false},
		{"EzhanTray", "", false},
		{"webview_message", appTitle, false},
		{"", appTitle, false},
	}
	for _, c := range cases {
		if got := matchMainWindow(c.cls, c.title); got != c.want {
			t.Errorf("matchMainWindow(%q, %q) = %v, want %v", c.cls, c.title, got, c.want)
		}
	}
}
