//go:build windows

// 交院元气e站 · Windows 外壳
//
// 内嵌 Go 服务（server.go）+ 系统 WebView2 窗口。单文件 exe，无需安装
// 任何东西；WebView2 运行时是 Win10/11 自带的 Edge 运行时（webview 库
// 内置 loader 会从注册表找到已安装的运行时，不需要随 exe 附带 DLL）。
// 托盘、窗口记忆、启动画面、取水成功小动效都在这里实现。
//
// Win32 调用全部走 LazyDLL + 本地定义的结构体，不依赖 x/sys 的窗口 API。
package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sync/atomic"
	"syscall"
	"time"
	"unsafe"

	"github.com/webview/webview_go"
	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

const (
	appTitle   = "交院元气e站"
	configDir  = "交院元气e站"
	configFile = "window.json"
	defWidth   = 420
	defHeight  = 800
)

var (
	quitting   int32
	trayShown  int32 // 是否已弹出过“已最小化到托盘”气泡
	mainHWND   uintptr
	trayHWND   uintptr
	origProc   uintptr
	trayIcon   uintptr
	subclassCb uintptr
	trayCb     uintptr
	webviewRef webview.WebView
	savedGeom  windowGeom

	// 标题栏图标句柄（WM_SETICON 交给窗口后由窗口持有，进程生命周期内不 DestroyIcon）。
	titleIconBig   uintptr
	titleIconSmall uintptr
	// 单实例互斥体句柄，进程生命周期内持有、不关闭。
	singleInstanceMutex uintptr
)

// ---------- 窗口几何记忆 ----------

type windowGeom struct {
	X int `json:"x"`
	Y int `json:"y"`
	W int `json:"w"`
	H int `json:"h"`
}

func configPath() string {
	dir, err := os.UserConfigDir()
	if err != nil {
		return ""
	}
	return filepath.Join(dir, configDir, configFile)
}

func loadGeom() windowGeom {
	g := windowGeom{W: defWidth, H: defHeight, X: -1, Y: -1}
	p := configPath()
	if p == "" {
		return g
	}
	b, err := os.ReadFile(p)
	if err != nil {
		return g
	}
	var saved windowGeom
	if json.Unmarshal(b, &saved) != nil {
		return g
	}
	if saved.W >= 320 && saved.W <= 1200 {
		g.W = saved.W
	}
	if saved.H >= 480 && saved.H <= 1200 {
		g.H = saved.H
	}
	if saved.X >= -100 && saved.X <= 3000 && saved.Y >= -100 && saved.Y <= 2000 {
		g.X, g.Y = saved.X, saved.Y
	}
	return g
}

func saveGeom(g windowGeom) {
	p := configPath()
	if p == "" {
		return
	}
	_ = os.MkdirAll(filepath.Dir(p), 0o755)
	b, err := json.Marshal(g)
	if err != nil {
		return
	}
	tmp := p + ".tmp"
	if os.WriteFile(tmp, b, 0o644) == nil {
		_ = os.Rename(tmp, p)
	}
}

// ---------- Win32 类型与调用 ----------

type rect struct{ Left, Top, Right, Bottom int32 }
type point struct{ X, Y int32 }
type guid struct {
	Data1        uint32
	Data2, Data3 uint16
	Data4        [8]byte
}

type wndclassEx struct {
	CbSize        uint32
	Style         uint32
	LpfnWndProc   uintptr
	CbClsExtra    int32
	CbWndExtra    int32
	HInstance     uintptr
	HIcon         uintptr
	HCursor       uintptr
	HbrBackground uintptr
	LpszMenuName  *uint16
	LpszClassName *uint16
	HIconSm       uintptr
}

type notifyIconData struct {
	CbSize           uint32
	HWnd             uintptr
	UID              uint32
	Flags            uint32
	CallbackMessage  uint32
	Icon             uintptr
	Tip              [128]uint16
	State            uint32
	StateMask        uint32
	Info             [256]uint16
	TimeoutOrVersion uint32
	InfoTitle        [64]uint16
	InfoFlags        uint32
	GuidItem         guid
	BalloonIcon      uintptr
}

var (
	user32   = windows.NewLazySystemDLL("user32.dll")
	shell32  = windows.NewLazySystemDLL("shell32.dll")
	kernel32 = windows.NewLazySystemDLL("kernel32.dll")

	procMessageBoxW              = user32.NewProc("MessageBoxW")
	procShellNotifyIcon          = shell32.NewProc("Shell_NotifyIconW")
	procCreatePopupMenu          = user32.NewProc("CreatePopupMenu")
	procAppendMenuW              = user32.NewProc("AppendMenuW")
	procTrackPopupMenu           = user32.NewProc("TrackPopupMenu")
	procDestroyMenu              = user32.NewProc("DestroyMenu")
	procSetForegroundWnd         = user32.NewProc("SetForegroundWindow")
	procShowWindow               = user32.NewProc("ShowWindow")
	procIsWindowVisible          = user32.NewProc("IsWindowVisible")
	procGetWindowRect            = user32.NewProc("GetWindowRect")
	procMoveWindow               = user32.NewProc("MoveWindow")
	procGetCursorPos             = user32.NewProc("GetCursorPos")
	procShellExecuteW            = shell32.NewProc("ShellExecuteW")
	procSetWindowLongPtrW        = user32.NewProc("SetWindowLongPtrW")
	procCallWindowProcW          = user32.NewProc("CallWindowProcW")
	procLoadImageW               = user32.NewProc("LoadImageW")
	procRegisterClassExW         = user32.NewProc("RegisterClassExW")
	procCreateWindowExW          = user32.NewProc("CreateWindowExW")
	procDefWindowProcW           = user32.NewProc("DefWindowProcW")
	procPostQuitMessage          = user32.NewProc("PostQuitMessage")
	procGetModuleHandleW         = kernel32.NewProc("GetModuleHandleW")
	procCreateMutexW             = kernel32.NewProc("CreateMutexW")
	procEnumWindows              = user32.NewProc("EnumWindows")
	procGetClassNameW            = user32.NewProc("GetClassNameW")
	procGetWindowTextW           = user32.NewProc("GetWindowTextW")
	procGetForegroundWnd         = user32.NewProc("GetForegroundWindow")
	procGetWindowThreadProcessId = user32.NewProc("GetWindowThreadProcessId")
	procGetCurrentThread         = kernel32.NewProc("GetCurrentThreadId")
	procAttachThreadInput        = user32.NewProc("AttachThreadInput")
	procBringWindowToTop         = user32.NewProc("BringWindowToTop")
	procSetActiveWindow          = user32.NewProc("SetActiveWindow")
	procSendMessageW             = user32.NewProc("SendMessageW")
)

const (
	wmClose      = 0x0010
	wmDestroy    = 0x0002
	wmSysCommand = 0x0112
	wmAppTray    = 0x8000 + 1
	scMinimize   = 0xF020
	swHide       = 0
	swShow       = 5
	swRestore    = 9
	gwlpWndproc  = -4
	nimAdd       = 0
	nimModify    = 1
	nimDelete    = 2
	nifMessage   = 0x00000001
	nifIcon      = 0x00000002
	nifTip       = 0x00000004
	nifInfo      = 0x00000010
	niifInfo     = 0x00000001
	mfString     = 0x00000000
	tpmRightBtn  = 0x0002
	tpmReturnCmd = 0x0100
	mbOK         = 0x00000000
	mbIconWarn   = 0x00000030
	wmRButtonUp  = 0x0205
	wmLButtonDbl = 0x0203
	wmLButtonUp  = 0x0202
	wmSetIcon    = 0x0080
	iconBig      = 1
	iconSmall    = 0

	errorAlreadyExists = 183
)

func utf16(s string) *uint16 {
	p, _ := syscall.UTF16PtrFromString(s)
	return p
}

func msgBox(text, caption string, flags uint32) {
	_, _, _ = syscall.SyscallN(procMessageBoxW.Addr(), 0,
		uintptr(unsafe.Pointer(utf16(text))),
		uintptr(unsafe.Pointer(utf16(caption))),
		uintptr(flags))
}

func showWindow(hwnd uintptr, cmd int) {
	_, _, _ = syscall.SyscallN(procShowWindow.Addr(), hwnd, uintptr(cmd))
}

func shellNotifyIcon(msg uint32, data *notifyIconData) bool {
	r, _, _ := syscall.SyscallN(procShellNotifyIcon.Addr(), uintptr(msg), uintptr(unsafe.Pointer(data)))
	return r != 0
}

func currentGeom() (windowGeom, bool) {
	if mainHWND == 0 {
		return windowGeom{}, false
	}
	var rc rect
	r, _, _ := syscall.SyscallN(procGetWindowRect.Addr(), mainHWND, uintptr(unsafe.Pointer(&rc)))
	if r == 0 {
		return windowGeom{}, false
	}
	return windowGeom{X: int(rc.Left), Y: int(rc.Top), W: int(rc.Right - rc.Left), H: int(rc.Bottom - rc.Top)}, true
}

func saveCurrentGeom() {
	if g, ok := currentGeom(); ok && g.W >= 200 && g.H >= 200 {
		saveGeom(g)
	}
}

// ---------- WebView2 运行时检测 ----------

// Win10/11 自带 Edge WebView2 运行时；webview 内置 loader 从注册表找它。
// 这里只做友好提示：找不到时不直接黑屏，而是告诉用户原因并用系统默认程序打开。
func webview2Installed() bool {
	const guid = `{F3017226-FE2A-4295-8BDF-00C3A9A7E4C5}`
	roots := []registry.Key{registry.LOCAL_MACHINE, registry.CURRENT_USER}
	for _, root := range roots {
		for _, view := range []uint32{0, registry.WOW64_32KEY} {
			k, err := registry.OpenKey(root,
				`SOFTWARE\Microsoft\EdgeUpdate\Clients\`+guid,
				registry.QUERY_VALUE|view)
			if err != nil {
				continue
			}
			v, _, err := k.GetStringValue("pv")
			k.Close()
			if err == nil && v != "" {
				return true
			}
		}
	}
	return false
}

func openURL(url string) {
	_, _, _ = syscall.SyscallN(procShellExecuteW.Addr(), 0,
		uintptr(unsafe.Pointer(utf16("open"))),
		uintptr(unsafe.Pointer(utf16(url))),
		0, 0, uintptr(swShow))
}

// ---------- 托盘 ----------

const (
	trayMenuShow = 1001
	trayMenuExit = 1002
)

func loadTrayIcon() uintptr {
	// 先用嵌进 exe 的主图标（go-winres 生成的 RT_GROUP_ICON，ID 为 1）。
	if h := loadModuleIcon(32, 32); h != 0 {
		return h
	}
	// 兜底：把内嵌的 ICO 写到临时文件再加载。
	return loadIconFile(32, 32)
}

// loadModuleIcon 从本 exe 的 RT_GROUP_ICON 资源（ID 1）加载指定尺寸的图标。
func loadModuleIcon(cx, cy int) uintptr {
	hMod, _, _ := syscall.SyscallN(procGetModuleHandleW.Addr(), 0)
	if hMod == 0 {
		return 0
	}
	r, _, _ := syscall.SyscallN(procLoadImageW.Addr(),
		hMod, uintptr(1), uintptr(1 /* IMAGE_ICON */),
		uintptr(cx), uintptr(cy), uintptr(0))
	return r
}

// loadIconFile 把内嵌 ICO 写到临时文件再加载指定尺寸的图标（资源加载失败时的兜底）。
func loadIconFile(cx, cy int) uintptr {
	tmp := filepath.Join(os.TempDir(), "ezhan-icon.ico")
	if err := os.WriteFile(tmp, iconICOBytes, 0o644); err != nil {
		return 0
	}
	r, _, _ := syscall.SyscallN(procLoadImageW.Addr(), 0,
		uintptr(unsafe.Pointer(utf16(tmp))), uintptr(1),
		uintptr(cx), uintptr(cy), uintptr(0x00000010 /* LR_LOADFROMFILE */))
	return r
}

func trayNotifyIconData() *notifyIconData {
	d := &notifyIconData{}
	d.CbSize = uint32(unsafe.Sizeof(*d))
	d.HWnd = trayHWND
	d.UID = 1
	d.Flags = nifMessage | nifIcon | nifTip
	d.CallbackMessage = wmAppTray
	d.Icon = trayIcon
	copy(d.Tip[:], syscall.StringToUTF16(appTitle))
	return d
}

func trayAdd() {
	if trayHWND == 0 {
		return
	}
	shellNotifyIcon(nimAdd, trayNotifyIconData())
}

func trayRemove() {
	if trayHWND == 0 {
		return
	}
	d := &notifyIconData{}
	d.CbSize = uint32(unsafe.Sizeof(*d))
	d.HWnd = trayHWND
	d.UID = 1
	shellNotifyIcon(nimDelete, d)
}

func trayBalloonOnce() {
	if !atomic.CompareAndSwapInt32(&trayShown, 0, 1) {
		return
	}
	d := trayNotifyIconData()
	d.Flags |= nifInfo
	copy(d.Info[:], syscall.StringToUTF16("已最小化到托盘，点击托盘图标可以恢复窗口。"))
	copy(d.InfoTitle[:], syscall.StringToUTF16(appTitle))
	d.TimeoutOrVersion = 5000
	d.InfoFlags = niifInfo
	shellNotifyIcon(nimModify, d)
}

func showMainWindow() {
	if mainHWND == 0 {
		return
	}
	bringWindowToFront(mainHWND)
}

// bringWindowToFront 把已有窗口恢复并带到前台。SetForegroundWindow
// 可能被前台锁拒绝（第二个实例刚由资源管理器启动时一般允许，但不保证），
// 拒绝时用 AttachThreadInput 临时挂到前台线程上再试一次。
func bringWindowToFront(hwnd uintptr) {
	showWindow(hwnd, swRestore)
	showWindow(hwnd, swShow)
	_, _, _ = syscall.SyscallN(procSetForegroundWnd.Addr(), hwnd)
	fg, _, _ := syscall.SyscallN(procGetForegroundWnd.Addr())
	if fg == hwnd {
		return
	}
	fgThread, _, _ := syscall.SyscallN(procGetWindowThreadProcessId.Addr(), fg, 0)
	curThread, _, _ := syscall.SyscallN(procGetCurrentThread.Addr())
	if fgThread == 0 || curThread == 0 || fgThread == curThread {
		return
	}
	_, _, _ = syscall.SyscallN(procAttachThreadInput.Addr(), curThread, fgThread, 1)
	_, _, _ = syscall.SyscallN(procSetForegroundWnd.Addr(), hwnd)
	_, _, _ = syscall.SyscallN(procBringWindowToTop.Addr(), hwnd)
	_, _, _ = syscall.SyscallN(procSetActiveWindow.Addr(), hwnd)
	_, _, _ = syscall.SyscallN(procAttachThreadInput.Addr(), curThread, fgThread, 0)
}

func quitApp() {
	if !atomic.CompareAndSwapInt32(&quitting, 0, 1) {
		return
	}
	saveCurrentGeom()
	trayRemove()
	if webviewRef != nil {
		webviewRef.Terminate()
	}
}

func trayWndProc(hwnd uintptr, msg uint32, wParam, lParam uintptr) uintptr {
	switch msg {
	case wmAppTray:
		switch uint32(lParam) {
		case wmRButtonUp: // 右键菜单
			menu, _, _ := syscall.SyscallN(procCreatePopupMenu.Addr())
			if menu == 0 {
				return 0
			}
			_, _, _ = syscall.SyscallN(procAppendMenuW.Addr(), menu, uintptr(mfString), uintptr(trayMenuShow), uintptr(unsafe.Pointer(utf16("显示窗口"))))
			_, _, _ = syscall.SyscallN(procAppendMenuW.Addr(), menu, uintptr(mfString), uintptr(trayMenuExit), uintptr(unsafe.Pointer(utf16("退出"))))
			_, _, _ = syscall.SyscallN(procSetForegroundWnd.Addr(), hwnd)
			var pt point
			_, _, _ = syscall.SyscallN(procGetCursorPos.Addr(), uintptr(unsafe.Pointer(&pt)))
			cmd, _, _ := syscall.SyscallN(procTrackPopupMenu.Addr(), menu,
				uintptr(tpmRightBtn|tpmReturnCmd), uintptr(uint32(pt.X)), uintptr(uint32(pt.Y)),
				0, hwnd, 0)
			_, _, _ = syscall.SyscallN(procDestroyMenu.Addr(), menu)
			switch uint32(cmd) {
			case trayMenuShow:
				showMainWindow()
			case trayMenuExit:
				quitApp()
			}
			return 0
		case wmLButtonUp: // 单击恢复（双击也会走到这里一次，showMainWindow 是幂等的）
			showMainWindow()
			return 0
		case wmLButtonDbl: // 双击恢复
			showMainWindow()
			return 0
		}
	case wmDestroy:
		_, _, _ = syscall.SyscallN(procPostQuitMessage.Addr(), 0)
		return 0
	}
	r, _, _ := syscall.SyscallN(procDefWindowProcW.Addr(), hwnd, uintptr(msg), wParam, lParam)
	return r
}

func subclassProc(hwnd uintptr, msg uint32, wParam, lParam uintptr) uintptr {
	switch msg {
	case wmClose:
		if atomic.LoadInt32(&quitting) == 0 {
			// 点 × 不退出，收到托盘里。
			saveCurrentGeom()
			showWindow(hwnd, swHide)
			trayBalloonOnce()
			return 0
		}
		saveCurrentGeom()
	case wmSysCommand:
		if wParam&0xFFF0 == scMinimize && atomic.LoadInt32(&quitting) == 0 {
			saveCurrentGeom()
			showWindow(hwnd, swHide)
			trayBalloonOnce()
			return 0
		}
	}
	r, _, _ := syscall.SyscallN(procCallWindowProcW.Addr(), origProc, hwnd, uintptr(msg), wParam, lParam)
	return r
}

// setupTrayAndSubclass 必须在 webview 的 UI 线程上跑（通过 Dispatch 调用）。
func setupTrayAndSubclass() {
	hwnd := uintptr(webviewRef.Window())
	if hwnd == 0 {
		return
	}
	mainHWND = hwnd

	// 标题栏图标：从本 exe 的 RT_GROUP_ICON 资源（ID 1）加载大/小两份图标，
	// 用 WM_SETICON 交给窗口（webview 建窗时没给窗口类设图标，所以标题栏一直是空白）。
	// 句柄由窗口持有，进程生命周期内不 DestroyIcon。
	titleIconBig = loadModuleIcon(32, 32)
	if titleIconBig == 0 {
		titleIconBig = loadIconFile(32, 32)
	}
	titleIconSmall = loadModuleIcon(16, 16)
	if titleIconSmall == 0 {
		titleIconSmall = loadIconFile(16, 16)
	}
	if titleIconBig != 0 {
		_, _, _ = syscall.SyscallN(procSendMessageW.Addr(), hwnd, uintptr(wmSetIcon), uintptr(iconBig), titleIconBig)
	}
	if titleIconSmall != 0 {
		_, _, _ = syscall.SyscallN(procSendMessageW.Addr(), hwnd, uintptr(wmSetIcon), uintptr(iconSmall), titleIconSmall)
	}

	// 恢复上次窗口位置和大小。
	if savedGeom.X >= 0 && savedGeom.Y >= 0 {
		_, _, _ = syscall.SyscallN(procMoveWindow.Addr(), hwnd,
			uintptr(savedGeom.X), uintptr(savedGeom.Y),
			uintptr(savedGeom.W), uintptr(savedGeom.H), uintptr(1))
	}

	// 子类化主窗口：拦截 × 与最小化。
	subclassCb = windows.NewCallback(subclassProc)
	r, _, _ := syscall.SyscallN(procSetWindowLongPtrW.Addr(), hwnd, uintptr(0xFFFFFFFFFFFFFFFC), subclassCb)
	if r != 0 {
		origProc = r
	}

	// 托盘隐藏窗口。
	hMod, _, _ := syscall.SyscallN(procGetModuleHandleW.Addr(), 0)
	className := utf16("EzhanTray")
	trayCb = windows.NewCallback(trayWndProc)
	wc := &wndclassEx{
		CbSize:        uint32(unsafe.Sizeof(wndclassEx{})),
		LpfnWndProc:   trayCb,
		HInstance:     hMod,
		LpszClassName: className,
	}
	if _, _, errno := syscall.SyscallN(procRegisterClassExW.Addr(), uintptr(unsafe.Pointer(wc))); errno != 0 {
		// 注册失败也不影响主窗口：没有托盘而已。
		return
	}
	r, _, _ = syscall.SyscallN(procCreateWindowExW.Addr(), 0,
		uintptr(unsafe.Pointer(className)), uintptr(unsafe.Pointer(utf16(""))),
		0, 0, 0, 0, 0, 0, 0, hMod, 0)
	if r == 0 {
		return
	}
	trayHWND = r
	trayIcon = loadTrayIcon()
	trayAdd()
}

// ---------- 取水成功小动效 ----------

// 在当前页面右下角弹一个水滴标志轻跳两下后消失，不动页面本身的内容。
const dropletJS = `(function(){if(document.getElementById('__yq_drop'))return;` +
	`var d=document.createElement('div');d.id='__yq_drop';` +
	`d.style.cssText='position:fixed;right:18px;bottom:18px;width:56px;height:56px;z-index:99999;pointer-events:none;';` +
	`d.innerHTML='<img src="/__logo.png" style="width:56px;height:56px;animation:__yq_bob .9s ease-in-out 2">';` +
	`var s=document.createElement('style');` +
	`s.textContent='@keyframes __yq_bob{0%,100%{transform:translateY(0) scale(1)}50%{transform:translateY(-14px) scale(1.08)}}';` +
	`document.head.appendChild(s);document.body.appendChild(d);` +
	`setTimeout(function(){d.remove();s.remove();},2000);})();`

// ---------- 单实例 ----------

// 命名互斥体名。v5/v6 沿用至今的名字，保持不变：正在跑的旧版和新版
// 之间也能互相认出来（改了名，旧实例在跑时新实例就认不出来了）。
const singleInstanceMutexName = "Local\\YuanqiEzhanSingleInstance"

// ensureSingleInstance 用命名互斥体保证同时只跑一个实例。
// 返回 true 表示本进程是第一个实例，可以继续启动；返回 false 表示已有实例
// 在跑（已把旧窗口带到前台），调用方应直接退出。
//
// v5/v6 的写法为什么失效：CreateMutexW 的结果不能靠事后再调一次
// GetLastError 来读。Go 的 syscall.SyscallN 本来就会把紧贴着那次调用的
// last-error 当作第三个返回值带回来，但旧代码把它丢掉了（h, _, _），
// 反而在 CreateMutexW 和 GetLastError 之间又去解析 GetLastError 这个
// LazyProc——首次解析要走 LoadLibraryExW + GetProcAddress，两次 Win32
// 调用插在中间；按微软文档，成功的函数也可能把 last-error 清成 0，
// 于是第二个实例读到的不是 183（ERROR_ALREADY_EXISTS）而是 0，
// 就以为自己是第一个实例，照常起服务、开窗口。修法：直接用
// CreateMutexW 那次 SyscallN 返回的 err，不再单独调 GetLastError。
func ensureSingleInstance() bool {
	h, _, lastErr := syscall.SyscallN(procCreateMutexW.Addr(), 0, 0,
		uintptr(unsafe.Pointer(utf16(singleInstanceMutexName))))
	if h == 0 {
		// 互斥体都建不出来（极少见）：不因这个拦住启动。
		return true
	}
	singleInstanceMutex = h // 进程生命周期内持有，不关闭。
	if lastErr != errorAlreadyExists {
		return true
	}
	// 已有实例在跑：把它的主窗口带到前台，然后退出。
	// 找窗口最多等 1.5 秒：第一个实例可能刚启动、窗口还没建出来；
	// 就算最后没找到也直接退出，绝不起第二个服务/窗口。
	for i := 0; i < 15; i++ {
		if hwnd := findMainWindow(); hwnd != 0 {
			bringWindowToFront(hwnd)
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	return false
}

// matchMainWindow 判断一个顶层窗口是不是本程序的主窗口：类名必须是
// webview 库的主窗口类 "webview"，标题必须是 appTitle，两个条件缺一不可。
// 这样托盘 helper 窗口（类名 EzhanTray）即使标题相同也永远不会被误认。
func matchMainWindow(cls, title string) bool {
	return cls == "webview" && title == appTitle
}

// findMainWindow 找第一个实例的主窗口。EnumWindows 枚举所有顶层窗口，
// 对每个窗口先核对类名是 "webview"，类名对上了再用 GetWindowTextW 取标题
// 核对是 appTitle，两个都对上才返回。先查类名再查标题，避免对任意窗口
// 发跨进程消息（GetClassNameW 不发消息；GetWindowTextW 对跨进程窗口会发
// WM_GETTEXT，只对已确认是本程序 webview 类的窗口才调）。
// 托盘窗口（EzhanTray）和消息窗口（webview_message）都不在这个类里，
// 子窗口 webview_widget 也不会被 EnumWindows 枚举到。
// 托盘隐藏（SW_HIDE）不影响枚举：EnumWindows 能找到隐藏的顶层窗口，
// 所以最小化到托盘后第二次双击照样能找回来。
//
// 旧写法（只按标题找窗口）为什么失效：托盘 helper 窗口和主窗口
// 标题相同（都是 appTitle），按标题找按 Z-order 返回第一个匹配的；
// 没登录时主窗口自启动后没被碰过，托盘窗口（后创建）排前面，于是
// bringWindowToFront 作用在 0x0 不可见窗口上，肉眼看不到任何变化。
func findMainWindow() uintptr {
	var found uintptr
	cb := windows.NewCallback(func(h, _ uintptr) uintptr {
		var cls [64]uint16
		n, _, _ := syscall.SyscallN(procGetClassNameW.Addr(), h,
			uintptr(unsafe.Pointer(&cls[0])), uintptr(len(cls)))
		if n <= 0 {
			return 1 // 继续
		}
		className := syscall.UTF16ToString(cls[:n])
		if className != "webview" {
			return 1 // 继续
		}
		var title [256]uint16
		m, _, _ := syscall.SyscallN(procGetWindowTextW.Addr(), h,
			uintptr(unsafe.Pointer(&title[0])), uintptr(len(title)))
		if m > 0 && matchMainWindow(className, syscall.UTF16ToString(title[:m])) {
			found = h
			return 0 // 停
		}
		return 1 // 继续
	})
	_, _, _ = syscall.SyscallN(procEnumWindows.Addr(), cb, 0)
	return found
}

func main() {
	// 单实例：第一个实例持有命名互斥体；已有实例在跑时把旧窗口带到前台就退出，
	// 不启动本地服务、不建托盘。
	if !ensureSingleInstance() {
		return
	}

	port, _, err := startServer()
	if err != nil {
		msgBox("本地服务启动失败："+err.Error()+"\n请检查是否已有其他程序占用了 8080-8090 端口。", appTitle, mbOK|mbIconWarn)
		return
	}
	localURL := fmt.Sprintf("http://127.0.0.1:%d", port)

	if !webview2Installed() {
		msgBox("未检测到 Microsoft Edge WebView2 运行时，无法在应用内打开界面。\n\n请先安装 WebView2 运行时（随新版 Edge / Win11 自带），或点“确定”后用系统默认程序打开本机服务页面继续使用。\n\n安装地址：https://developer.microsoft.com/microsoft-edge/webview2/",
			appTitle, mbOK|mbIconWarn)
		openURL(localURL)
		msgBox("本地服务正在运行，已打开的页面里可以继续使用。\n点“确定”退出服务。", appTitle, mbOK)
		return
	}

	savedGeom = loadGeom()

	w := webview.New(false)
	webviewRef = w
	defer w.Destroy()
	w.SetTitle(appTitle)
	w.SetSize(savedGeom.W, savedGeom.H, webview.HintNone)

	// 取水码成功 -> 水滴轻弹。
	OnWaterCodeSuccess = func() {
		if webviewRef != nil {
			webviewRef.Dispatch(func() { webviewRef.Eval(dropletJS) })
		}
	}

	w.Dispatch(setupTrayAndSubclass)

	// 定期保存窗口大小位置（只在可见且变化时写盘）。
	stopSave := make(chan struct{})
	go func() {
		var last windowGeom
		for {
			select {
			case <-stopSave:
				return
			case <-time.After(2 * time.Second):
			}
			if mainHWND == 0 || atomic.LoadInt32(&quitting) != 0 {
				continue
			}
			vis, _, _ := syscall.SyscallN(procIsWindowVisible.Addr(), mainHWND)
			if vis == 0 {
				continue
			}
			g, ok := currentGeom()
			if !ok {
				continue
			}
			if g != last && g.W >= 200 && g.H >= 200 {
				last = g
				saveGeom(g)
			}
		}
	}()

	w.Navigate(localURL + "/__splash")
	w.Run()

	close(stopSave)
}
