# 交院元气e站 · Windows exe 版（Go 源码）

当前版本：0.1。

单文件 exe：内嵌一个只听本机（127.0.0.1）的本地服务 + 系统 WebView2 窗口，
打开就是元气e站的网页版。不用安装，不连任何其他服务器，不保存任何数据。

## 先看懂它做什么

- `server.go`：本地服务。发 `public/` 里的网页文件；接网页的 POST `/actions`，
  按官方小程序的规则签名后转发到官方网关，再把结果原样带回网页。
  只用 Go 标准库。
- `main_windows.go`：Windows 外壳。WebView2 窗口、托盘、窗口位置记忆、
  启动画面、取水成功时的小水滴动效、单实例（同时只跑一个）。
- `main.go`：Linux/macOS 测试入口，只跑本地服务、不开窗口，用来验证逻辑。
- `splash.go`：启动页（短暂展示后自动切到首页）。
- `icon_embed.go` + `icon.ico`：托盘图标兜底用的内嵌图标（官方 logo）。
- `server_test.go`：对照测试，固定时间戳和随机数，Go 版签名和 Node 版逐字节比对。
- `main_windows_test.go`：单实例回归测试（互斥体二次调用识别、主窗口“类名 + 标题”双重匹配）。
- `BUILD.md`：构建说明（工具链、交叉编译命令、单实例实现要点）。
- `winres/`：exe 的图标（6 档 PNG，由官方 logo 生成）+ manifest（DPI 设置）+ 版本信息。
- `winshim/EventToken.h`：交叉编译用的小垫片，见下面说明。
- `pecheck/`：小工具，检查编出来的 exe 里图标、版本信息、manifest 是否齐全。
- `test/`：生成对照测试期望值的小脚本（Node），见“跑测试”一节。

## 准备工作

1. 装 Go 1.27.5 或更新版（本源码用 go 1.27.5 开发）。
2. 装 mingw-w64 交叉编译器（Linux 上编 Windows exe 用）：
   Debian/Ubuntu：`sudo apt install g++-mingw-w64-x86-64`
3. 装 Node.js（只在生成对照测试期望值时用，平时构建不需要）。
4. 填配置：复制 `secrets.go.example` 为 `secrets.go`，把 4 个 `YOUR_xxx`
   换成真实值（每个值的含义、从哪里来、填错会怎样，模板里都写了）。
   `secrets.go` 已被 `.gitignore` 排除，**不要提交**。
5. 放前端：构建前把 `../assets/frontend/*` 复制到本目录的 `public/`：
   ```sh
   rm -rf public && mkdir public
   cp -r ../assets/frontend/* public/
   ```
   `public/` 也不进仓库。前端换版时只替换这个目录，不用改 Go 代码。

## 构建（在 Linux 上交叉编译出 Windows exe）

```sh
cd exe
export PATH=/path/to/go1.27.5/bin:$PATH   # 换成你本机 Go 的实际路径
export GOPROXY=https://goproxy.cn,direct GOSUMDB=off
go test ./...   # 先跑对照测试，通过再编译
CGO_ENABLED=1 GOOS=windows GOARCH=amd64 \
  CC=x86_64-w64-mingw32-gcc CXX=x86_64-w64-mingw32-g++ \
  CGO_CXXFLAGS="-I$PWD/winshim" \
  go build -trimpath -ldflags='-s -w -H windowsgui' \
  -o '../release/交院元气e站.exe' .
go run ./pecheck '../release/交院元气e站.exe'
```

说明：

- `winshim` 是因为 WebView2 的头文件引用了 `EventToken.h`，
  而 mingw 自带的是小写 `eventtoken.h`，垫片只是转一下大小写。
- WebView2 运行时不用随 exe 附带：webview 库内置 loader，
  会从注册表找系统已装的运行时（Win11 自带，Win10 装 Edge 即有）。
  没装运行时的机器上，exe 会弹提示并用系统默认程序打开本机服务页面。
- `-H windowsgui` 让 exe 启动时不弹黑窗口。

## 改图标 / 版本信息 / manifest 时

图标、版本信息、manifest 由 `winres.json` 描述，用 go-winres 生成 `.syso`
再编进 exe：

```sh
go-winres make --in winres/winres.json --out rsrc_windows_amd64.syso
```

- 只有改图标、版本信息或 manifest 时才需要重跑这一步，平时构建不用管。
- 生成的 `.syso` **不要提交进仓库**（已在 `.gitignore` 里），
  需要的人在自己机器上跑上面这条命令生成。
- 图标 PNG 在 `winres/` 里，共 6 档（16/32/48/64/128/256），
  由 `../assets/icon/icon-512.png`（官方 logo）缩放生成；
  托盘兜底用的 `icon.ico` 也是同一套官方 logo（`../assets/icon/icon.ico`）。

## 跑测试

```sh
go test ./...
```

对照测试（`TestGatewayMatchesNode`）读 `test/sign-expect.json` 里的期望值。
公开仓库里的这份期望文件是用**占位盐**算出来的，只与同样填了占位值的
`secrets.go` 配对，用于验证签名逻辑本身；填了真实值之后，先重新生成：

```sh
SIGN_SALT=<真实盐> node test/sign-expect.mjs
go test ./...
```

不要把用真实盐算出的 `sign-expect.json` 提交进仓库。

## 用起来是什么样

- 双击 exe：先出启动页（不到 1 秒），然后进首页。第一次打开要登录（学工号 + 密码），
  密码只用来登录一次，不保存。
- 本地服务只听 127.0.0.1，端口从 8080 起顺延找空闲的，最多试到 8090；
  端口被占用顺延时，启动页里会有一行提示，不用手动处理。
- 点右上角 × 或点最小化：窗口收到托盘里，不退出程序；
  第一次收到托盘时会弹一次气泡提示，点托盘图标恢复窗口。
  右键托盘图标有“显示窗口 / 退出”。
- 窗口的大小和位置会被记住，下次打开恢复到上次的样子。
  记在 `%APPDATA%\交院元气e站\window.json`（系统通用路径，不是写死在本机某个位置）。
- 取水码取成功时，页面右下角会弹一个小水滴轻跳两下。
- 已经开着一个时再双击 exe：不会起第二个，只把已有的窗口带到前面。
  找窗口时按“类名 `webview` + 标题”双重匹配，托盘 helper 窗口不会被误认。

## 哪些东西不在这个目录里（有意排除）

- `secrets.go`：真实配置，只留了模板 `secrets.go.example`。
- `rsrc_windows_amd64.syso`：构建产物，改图标时自己生成，不进仓库。
- `public/`：前端构建产物，构建前从 `../assets/frontend/` 复制，不进仓库。
- 编好的 exe、工具链压缩包、旧的测试期望文件（用真实盐算出的那份已删掉，
  现在的 `test/sign-expect.json` 是用占位盐重新算的）。
