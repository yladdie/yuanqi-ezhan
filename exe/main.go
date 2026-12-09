//go:build !windows

// Linux/macOS 测试入口：只跑内嵌服务（不含窗口），用于等效验证。
package main

import (
	"fmt"
	"os"
)

func main() {
	port, fallback, err := startServer()
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	fmt.Printf("交院元气e站本地服务已启动，端口 %d（顺延：%v）\n", port, fallback)
	fmt.Printf("本机打开： http://127.0.0.1:%d\n", port)
	select {}
}
