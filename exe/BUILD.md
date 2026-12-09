# 交院元气e站 exe · 构建说明

当前版本：0.1。

成品：单文件 `交院元气e站.exe`。
路线：Go + webview_go（系统 WebView2）+ Go 标准库内嵌服务，mingw-w64 交叉编译。

## 源码（本目录）

- `server.go` — 本机服务实现（静态服务 + POST /actions 签名转发），只用标准库。
- `main_windows.go` — WebView2 窗口、托盘、窗口记忆、启动页、取水成功水滴动效、WebView2 缺失兜底、单实例。
- `main.go` — Linux 测试入口（只跑服务，用于等效验证）。
- `splash.go` — 启动页；`icon_embed.go` + `icon.ico` — 托盘图标兜底（官方 logo）。
- `server_test.go` / `main_windows_test.go` — 对照测试与单实例回归测试。
- `winres/` — 图标（6 档 PNG，由官方 logo 生成）+ manifest（PerMonitorV2）+ 版本信息（0.1.0.0）。
- `winshim/EventToken.h` — 垫片：WebView2.h 引用 `EventToken.h`，mingw 自带的是小写 `eventtoken.h`。
- `pecheck/` — PE 资源校验小工具（`go run ./pecheck <exe>`）。
- `test/sign-expect.mjs` — 生成 Node 版期望签名，供 `go test` 对照。

`public/`（前端资源）构建前从 `../assets/frontend/` 复制过来，不进仓库；换新版前端时只替换这个目录。

## 工具链

- Go 1.27.5 或更新版。
- mingw-w64 g++（Linux 上交叉编译用）：Debian/Ubuntu 装 `g++-mingw-w64-x86-64`。
- go-winres：只在改图标 / 版本信息 / manifest 时用（见 `exe/README.md`）。
- Node.js：只在生成对照测试期望值时用，平时构建不需要。

## 构建（在 Linux 上交叉编译出 Windows exe）

```sh
cd exe
rm -rf public && mkdir public
cp -r ../assets/frontend/* public/
export PATH=/path/to/go1.27.5/bin:$PATH   # 换成你本机 Go 的实际路径
export GOPROXY=https://goproxy.cn,direct GOSUMDB=off
go test ./...   # 签名对照 + 静态服务 + 单实例回归测试
CGO_ENABLED=1 GOOS=windows GOARCH=amd64 \
  CC=x86_64-w64-mingw32-gcc CXX=x86_64-w64-mingw32-g++ \
  CGO_CXXFLAGS="-I$PWD/winshim" \
  go build -trimpath -ldflags='-s -w -H windowsgui' \
  -o '交院元气e站.exe' .
go run ./pecheck '交院元气e站.exe'
```

注意：`go-winres make` 只有改图标/版本信息/manifest 时才需重跑（`.syso` 不进仓库，
构建前按 `exe/README.md` 里的步骤自己生成）。

## 已知事项

- WebView2Loader.dll 不用随 exe 附带：webview 库内置 loader，先找 exe 旁的 DLL，
  找不到就从注册表找系统已装的 WebView2 运行时（Win11 自带，Win10 装 Edge 即有）。
  未装运行时的机器上，exe 会弹提示并用浏览器打开本机服务（兜底分支，未在 Windows 实测）。
- 窗口记忆存在 `%APPDATA%\交院元气e站\window.json`。
- 单实例用命名互斥体 `Local\YuanqiEzhanSingleInstance`，第二个实例把旧窗口带到前台后退出。
  找已有主窗口时按“类名 `webview` + 标题”双重匹配（见 `main_windows.go` 里的
  `findMainWindow` / `matchMainWindow`）：托盘 helper 窗口即使标题相同也不会被误认，
  否则未登录时第二次双击可能把前台带到 0x0 不可见窗口上、主窗口弹不出来。
  托盘图标单击（WM_LBUTTONUP）即恢复主窗口，双击分支保留。
- 窗口标题栏图标用 WM_SETICON 从 RT_GROUP_ICON（ID 1）加载 32x32/16x16 两份。
