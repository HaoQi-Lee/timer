//go:build windows

package main

import (
	"os"
	"sync"
	"unsafe"

	toast "git.sr.ht/~jackmordaunt/go-toast/v2"
	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

// Win32：多屏摆位、系统通知、开机自启要用的几个调用。
var (
	procMonitorFromPoint         = user32DLL.NewProc("MonitorFromPoint")
	procSetWindowPos             = user32DLL.NewProc("SetWindowPos")
	procGetWindowThreadProcessId = user32DLL.NewProc("GetWindowThreadProcessId")
)

// pointVal 把物理屏幕坐标打包成 MonitorFromPoint 要的按值 POINT 参数
// （x86-64 上 8 字节结构体直接进一个寄存器：低 32 位 X、高 32 位 Y，
// 传指针的话会被当成一个垃圾坐标，永远落在屏幕外）。
func pointVal(x, y int) uintptr {
	return uintptr(uint32(x)) | uintptr(uint32(y))<<32
}

// SetWindowPos 的标志位。
const (
	swpNoSize     = 0x0001
	swpNoZOrder   = 0x0004
	swpNoActivate = 0x0010
)

// nativePlaceWindow 按物理绝对坐标把窗口摆到 (x, y)。
//
// 不走 Wails 的 WindowSetPosition：它在 Windows 上是"当前显示器工作区
// 相对坐标"，而记住的位置来自 GetWindowRect 的物理绝对坐标，多屏时会错位。
// 坐标不落在任何一块屏幕上（比如副屏被拔了）时返回 false。
func nativePlaceWindow(title string, x, y int) bool {
	name, err := windows.UTF16PtrFromString(title)
	if err != nil {
		return false
	}
	hwnd, _, _ := procFindWindowW.Call(0, uintptr(unsafe.Pointer(name)))
	if hwnd == 0 {
		return false
	}
	// MONITOR_DEFAULTTONULL：坐标不在任何屏幕上时返回 NULL
	mon, _, _ := procMonitorFromPoint.Call(pointVal(x, y), 0)
	if mon == 0 {
		return false
	}
	ret, _, _ := procSetWindowPos.Call(hwnd, 0, uintptr(x), uintptr(y), 0, 0,
		swpNoSize|swpNoZOrder|swpNoActivate)
	return ret != 0
}

// unblurMainWindow 关掉主窗口背后的毛玻璃，让圆角外的透明像素原样露出桌面。
//
// 主窗口开了 WindowIsTranslucent（Wails 在 Windows 上给的是
// ACCENT_ENABLE_BLURBEHIND），而主体卡片是圆角的、正好铺满整扇窗，
// 四个圆角外的透明像素就把后面的桌面糊成了一片。和桌宠窗口同一个病因、
// 同一个药方，见 setWindowAccent。
//
// 在 OnStartup 里调：Wails 建窗口时就把 accent 设上了，OnStartup 紧跟在
// 建窗之后触发（通常早于窗口显示），赶在第一帧前关掉，不会先糊一下再变清。
func unblurMainWindow() {
	hwnd := findOwnWindow(mainWindowTitle)
	if hwnd == 0 {
		return
	}
	setWindowAccent(hwnd, accentDisabled)
	clearWindowBackgroundBrush(hwnd)
}

// findOwnWindow 按标题找本进程的顶层窗口，找不到或不是本进程的就返回 0。
//
// 只认自己的窗口：别的程序完全可能开一个同标题的窗口（比如浏览器），
// 不能把人家的毛玻璃给关了。
func findOwnWindow(title string) uintptr {
	name, err := windows.UTF16PtrFromString(title)
	if err != nil {
		return 0
	}
	hwnd, _, _ := procFindWindowW.Call(0, uintptr(unsafe.Pointer(name)))
	if hwnd == 0 {
		return 0
	}
	var pid uint32
	procGetWindowThreadProcessId.Call(hwnd, uintptr(unsafe.Pointer(&pid)))
	if pid != windows.GetCurrentProcessId() {
		return 0
	}
	return hwnd
}

// toastOnce 保证应用元数据只注册一次。
var toastOnce sync.Once

// nativeNotify 弹一条 Windows 系统通知。
func nativeNotify(title, body string) {
	toastOnce.Do(func() {
		// 注册应用的 AppUserModelID，通知才能正常显示与分组
		_ = toast.SetAppData(toast.AppData{AppID: mainWindowTitle})
	})
	n := toast.Notification{AppID: mainWindowTitle, Title: title, Body: body}
	_ = n.Push()
}

// 注册表 Run 键：当前用户登录时自动启动。
const (
	runKeyPath   = `Software\Microsoft\Windows\CurrentVersion\Run`
	runValueName = "WorkTimer"
)

// applyAutoStart 把"登录自启"写进（或从中删掉）注册表。
func applyAutoStart(on bool) error {
	key, err := registry.OpenKey(registry.CURRENT_USER, runKeyPath, registry.SET_VALUE)
	if err != nil {
		return err
	}
	defer key.Close()

	if !on {
		if err := key.DeleteValue(runValueName); err != nil && err != registry.ErrNotExist {
			return err
		}
		return nil
	}
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	// 路径里可能有空格，加引号免得被当成命令行参数截断
	return key.SetStringValue(runValueName, `"`+exe+`"`)
}
