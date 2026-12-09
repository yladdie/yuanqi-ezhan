//go:build windows

package main

import _ "embed"

// 托盘图标兜底用的 ICO：官方 logo（见 ../assets/icon/icon.ico），
// 和发布版 exe 里用的是同一套。winres 生成的 .syso 里也是同一套官方 logo。

//go:embed icon.ico
var iconICOBytes []byte
