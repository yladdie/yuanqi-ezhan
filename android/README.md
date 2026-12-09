# 交院元气e站 — Android 版

当前版本：0.1。

Android 客户端源码。应用本身是一个壳：内嵌本机 HTTP 服务（只监听
127.0.0.1，端口 8080 起依次尝试），WebView 打开它，前端页面用的是
仓库里同一份预建前端产物（见顶层 `assets/frontend/`）；登录、取水码、下单、钱包支付
等请求由壳内的 `Gateway` 转发到元气e站网关并按官方规则签名。

本仓库是**公开清理版**：源码里不含任何真实密钥、真实服务器地址
和真实学校标识，构建前必须先按下面「填写配置」填入你自己的值，
且填了真实值的源码不要再提交回公开仓库。

## 目录结构

```
android/
  build.sh            构建脚本（aapt2 + javac + d8 + zipalign + apksigner，无 Gradle）
  README.md           本文件
  AndroidManifest.xml 包名 com.yuanqi.ezhan，权限见「权限与网络」
  src/com/yuanqi/ezhan/
    MainActivity.java   单 Activity：启动本机服务，WebView 打开它
    LocalServer.java    内嵌本机 HTTP 服务（静态文件 + POST /actions 转发网关）
    Gateway.java        网关请求构造与发送（需填网关地址 / appid / 组织编码）
    Signer.java         请求签名（需填签名盐）
    Json.java           最小 JSON 解析/序列化（无第三方依赖）
    ExportBridge.java   导出 Excel（CSV）原生桥接：前端调 window.YuanqiEzhan.saveCsv
  res/                  图标与字符串（官方 logo，见「图标说明」）
  test/
    SignTest.java       签名等效验证（MD5 向量 + 三种请求风格构造）
    TestServer.java     Linux 下用目录版 AssetLoader 跑 LocalServer 供 curl 验证
    connect-shim.mjs    测试专用 CONNECT 中转（仅 Linux 测试时用，真机不用）
  assets/               前端构建产物（构建脚本自动从 ../assets/frontend 同步，不进仓库）
  build/、out/          构建中间产物与成品 apk（不进仓库）
  debug.keystore        调试签名密钥（自己生成，绝不进仓库）
```

`K.java`（异或解码 helper）在公开版里已删除：原来的 S1/S2/S3、B1/B2/B3、
I1/I2、O1 编码数组全部换成了明文占位常量，解码 helper 不再被任何
文件引用。编码只是障眼法、反编译后一眼可解，真正起作用的是不把
真实值放进仓库。

## 环境要求

- JDK 17（`javac`、`keytool` 在 PATH 里，或设置 `JAVA_HOME`）
- Android SDK：设置环境变量 `ANDROID_HOME`，SDK 内须有
  `platforms/android-34/android.jar` 和
  `build-tools/34.0.0`（`aapt2`、`d8`、`zipalign`、`apksigner`）
- Python 3（构建脚本用它把 `classes.dex` 装进 apk）

## 准备前端产物

前端构建产物在顶层 `assets/frontend/` 里，不随本目录提交。构建脚本会在打包前
自动把 `../assets/frontend/` 同步进本目录的 `assets/`（只删 `assets`
内容，不动源码）；也可以手动复制：

```sh
cd android
mkdir -p assets
cp -r ../assets/frontend/* assets/
```

确认 `assets/index.html` 存在后再构建；缺失时 `build.sh` 会直接
报错退出。`assets/` 不进仓库，每次构建前重新同步即可。

## 填写配置

源码里有 4 个必须填的占位符，全部只在你本地改，不要提交：

| 文件 | 占位符 | 填什么 |
| --- | --- | --- |
| `src/com/yuanqi/ezhan/Signer.java` | `YOUR_SIGN_SALT` | 签名盐原文（见该文件头注释：是什么、从哪里来、公开的风险） |
| `src/com/yuanqi/ezhan/Gateway.java` | `YOUR_GATEWAY_HOST` / `YOUR_GATEWAY_PATH` | 网关基础地址，形如 `https://<网关域名>/<路径前缀>` |
| `src/com/yuanqi/ezhan/Gateway.java` | `YOUR_APP_ID` | 官方小程序的 appid |
| `src/com/yuanqi/ezhan/Gateway.java` | `YOUR_ORG_CODE` | 学校/组织在元气e站平台的组织编码 |

占位符未填时 `build.sh` 会先警告并等你确认才继续；填了占位符
的包发出的签名是错的，网关会拒绝，属正常现象。

## 构建步骤

```sh
cd android
bash build.sh
```

首次运行会生成 debug keystore 并提示你设置口令（见「签名」）。
成功后产物在 `out/交院元气e站.apk`，脚本最后会打印
`aapt2 dump badging` 与 `apksigner verify` 的结果供核对。

只做语法检查、不打包，可用：

```sh
javac -encoding UTF-8 -source 8 -target 8 \
  -bootclasspath "$ANDROID_HOME/platforms/android-34/android.jar" \
  -cp "$ANDROID_HOME/platforms/android-34/android.jar" \
  -d /tmp/yuanqi-classes src/com/yuanqi/ezhan/*.java
```

跑签名测试（需先填好配置，见 `test/SignTest.java` 文件头说明）：

```sh
javac -encoding UTF-8 -source 8 -target 8 \
  -bootclasspath "$ANDROID_HOME/platforms/android-34/android.jar" \
  -cp "$ANDROID_HOME/platforms/android-34/android.jar" \
  -d /tmp/yuanqi-test-classes \
  src/com/yuanqi/ezhan/*.java test/SignTest.java
java -cp /tmp/yuanqi-test-classes com.yuanqi.ezhan.SignTest
```

## 图标说明

`res/` 里的图标就是元气e站官方 logo，和发布版 apk 用的是同一套：

- `res/mipmap-xxxhdpi/ic_launcher.png`（192×192，传统图标）
- `res/mipmap-xxxhdpi/ic_launcher_foreground.png` /
  `ic_launcher_background.png`（512×512，自适应图标的前景/背景）
- `res/mipmap-anydpi-v26/ic_launcher.xml`（自适应图标定义，
  引用上面两个 `@mipmap/ic_launcher_foreground` /
  `@mipmap/ic_launcher_background`）

源文件在仓库 `assets/icon/`（`icon-512.png`、`icon-192.png`、
`android/ic_launcher_foreground.png`、
`android/ic_launcher_background.png`）。换图标时同步替换这三处
即可；包名、应用名（`res/values/strings.xml` 里的 `交院元气e站`）
保持不变。

## 签名说明

- 本仓库不提供任何 keystore。构建脚本用的是**自备 / 自生成 debug
  keystore 流程**：`debug.keystore` 不存在时用 `keytool` 生成（RSA 2048，
  有效期 10000 天，别名默认 `yuanqi`），存在则复用。
- 口令不写文件：优先读环境变量 `KEYSTORE_PASS`（密钥口令默认与
  之相同，可用 `KEY_PASS` 单独指定；别名可用 `KEY_ALIAS` 修改），
  未设置时构建脚本交互式提示输入（终端不回显）。
- `debug.keystore`、构建中间产物（`build/`）、成品（`out/`）
  和 `assets/` 都不进仓库（顶层 `.gitignore` 已覆盖）。
- 换电脑或丢失 keystore 后，无法再用同一签名升级已安装的旧版，
  只能卸载重装；请自行备份好 keystore 和口令。
- 注意：本公开版不附带任何已签过名的 apk；需要验证签名请按上面步骤自己构建。

## 权限与网络

`AndroidManifest.xml` 只申请三个权限：`INTERNET`、
`ACCESS_NETWORK_STATE`，以及 `WRITE_EXTERNAL_STORAGE`（仅 Android 9
及以下，`maxSdkVersion="28"`）。存储权限只在用户点“导出 Excel”、
且系统版本需要时才由 `ExportBridge` 发起申请，启动时不申请；
Android 10+ 走 MediaStore 写下载目录，不需要该权限。`usesCleartextTraffic="true"` 存在的原因
写在 manifest 的注释里：WebView 打开的是本机回环服务
`http://127.0.0.1:<端口>/`，该流量不经过任何网络；对外网关请求
仍走 HTTPS。本机服务只绑定 127.0.0.1，不对外监听。
