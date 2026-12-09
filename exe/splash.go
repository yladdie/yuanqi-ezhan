// 启动页：水滴 logo + 名称，短暂展示后自动切到本机服务首页。
// 端口被占用顺延时，在页内显示一行提示。
package main

import (
	"fmt"
	"strings"
)

func splashHTML(port int, portFallback bool) string {
	notice := ""
	if portFallback {
		notice = fmt.Sprintf(`<p class="warn">提示：8080 端口被占用，已改用 %d 端口（本机访问地址已自动切换，无需操作）</p>`, port)
	}
	return `<!doctype html>
<html lang="zh-CN"><head><meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>交院元气e站</title>
<style>
body{margin:0;height:100vh;display:flex;flex-direction:column;align-items:center;justify-content:center;background:#eaf6ff;font-family:"Microsoft YaHei","PingFang SC",sans-serif;color:#334155}
img{width:96px;height:96px;animation:bob 1.6s ease-in-out infinite}
@keyframes bob{0%,100%{transform:translateY(0)}50%{transform:translateY(-8px)}}
h1{font-size:22px;margin:18px 0 6px;color:#0f3b66}
p{font-size:13px;color:#64748b;margin:4px 0}
p.warn{color:#b45309;background:#fef3c7;border-radius:8px;padding:6px 12px;max-width:340px;text-align:center}
.bar{width:180px;height:4px;border-radius:2px;background:#cfe8fb;margin-top:18px;overflow:hidden}
.bar i{display:block;height:100%;width:40%;border-radius:2px;background:#1f7dfb;animation:slide 1.1s ease-in-out infinite}
@keyframes slide{0%{transform:translateX(-100%)}100%{transform:translateX(450%)}}
</style></head>
<body>
<img src="/__logo.png" alt="元气e站">
<h1>交院元气e站</h1>
<p>正在启动本地服务…</p>` + notice + `
<div class="bar"><i></i></div>
<script>setTimeout(function(){location.replace("/");},900);</script>
</body></html>`
}

var _ = strings.TrimSpace
