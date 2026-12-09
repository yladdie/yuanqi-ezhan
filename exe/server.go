// 交院元气e站 · Windows exe 版内嵌服务
//
// 本机服务实现：
//  1. 发 public/ 里的网页文件；
//  2. 接网页 POST /actions，按小程序规则签名后转发到官方网关，
//     再把结果原样带回网页。
//
// 不保存任何数据，不连任何其他服务器。只用 Go 标准库。
package main

import (
	"bytes"
	"context"
	"crypto/md5"
	"crypto/rand"
	"embed"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"math/big"
	"net"
	"net/http"
	"net/url"
	"path"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

//go:embed public
var publicFS embed.FS

//go:embed icon-512.png
var logoPNG []byte

// 运行时必需常量（网关地址、应用标识、组织代码、签名盐）见 secrets.go。
// 公开仓库里只有模板 secrets.go.example，真实值不要提交。

// OnWaterCodeSuccess 由 Windows 主窗口设置：取水码成功取到时触发小动效。
// Linux 测试版留空。
var OnWaterCodeSuccess func()

func md5Hex(text string) string {
	sum := md5.Sum([]byte(text))
	return hex.EncodeToString(sum[:])
}

// pickScalars 只保留标量字段（string / number / boolean）。
func pickScalars(payload map[string]interface{}) map[string]interface{} {
	out := map[string]interface{}{}
	for k, v := range payload {
		switch v.(type) {
		case string, json.Number, bool:
			out[k] = v
		}
	}
	return out
}

func scalarString(v interface{}) string {
	switch t := v.(type) {
	case string:
		return t
	case json.Number:
		return t.String()
	case bool:
		if t {
			return "true"
		}
		return "false"
	}
	return fmt.Sprint(v)
}

func signParams(params map[string]interface{}) string {
	keys := make([]string, 0, len(params))
	for k := range params {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var raw strings.Builder
	for _, k := range keys {
		raw.WriteString(k)
		raw.WriteString(scalarString(params[k]))
	}
	raw.WriteString(salt)
	return md5Hex(raw.String())
}

// signFields 生成一组 sign/ts/nonce。ts/nonce 可注入固定值供对照测试。
func signFields(payload map[string]interface{}, ts, nonce string) (sign, tsOut, nonceOut string) {
	if ts == "" {
		ts = strconv.FormatInt(time.Now().UnixMilli(), 10)
	}
	if nonce == "" {
		// 对齐 JS String(Math.random())：0.xxx 的最短十进制表示。
		n, err := rand.Int(rand.Reader, big.NewInt(1<<53))
		if err == nil {
			nonce = strconv.FormatFloat(float64(n.Int64())/float64(1<<53), 'g', -1, 64)
			if !strings.HasPrefix(nonce, "0.") {
				nonce = "0." + strings.TrimPrefix(nonce, "0")
				if nonce == "0." {
					nonce = "0"
				}
			}
		} else {
			nonce = "0.5"
		}
	}
	scalars := pickScalars(payload)
	scalars["ts"] = ts
	scalars["nonce"] = nonce
	return signParams(scalars), ts, nonce
}

var gatewayPathRe = regexp.MustCompile(`^/(app|operator|dsoporder)/[A-Za-z0-9/._-]+$`)

// gatewayResult：网关调用返回 {status, body}。
type gatewayResult struct {
	Status int
	Body   string
}

// gateway 转发一次网关请求。signOverride 供测试注入固定 ts/nonce（nil = 每次新生成）。
func gateway(args map[string]interface{}, signOverride func(payload map[string]interface{}) (sign, ts, nonce string)) (gatewayResult, error) {
	pathVal, _ := args["path"].(string)
	style, _ := args["style"].(string)
	if _, ok := args["style"]; !ok {
		style = "body"
	}
	payload, _ := args["payload"].(map[string]interface{})
	if _, ok := args["payload"]; !ok {
		payload = map[string]interface{}{}
	}
	tokenVal, tokenPresent := args["token"]

	if !gatewayPathRe.MatchString(pathVal) || len(pathVal) > 200 {
		return gatewayResult{}, fmt.Errorf("请求路径不正确")
	}
	if style != "plain" && style != "body" && style != "params" {
		return gatewayResult{}, fmt.Errorf("请求方式不正确")
	}
	if args["payload"] != nil {
		if _, ok := args["payload"].(map[string]interface{}); !ok {
			return gatewayResult{}, fmt.Errorf("请求内容不正确")
		}
	}
	if tokenPresent && tokenVal != nil {
		ts, ok := tokenVal.(string)
		if !ok || len(ts) > 8192 {
			return gatewayResult{}, fmt.Errorf("登录凭证不正确")
		}
	}
	token, _ := tokenVal.(string)

	fresh := func(payload map[string]interface{}) (string, string, string) {
		if signOverride != nil {
			return signOverride(payload)
		}
		return signFields(payload, "", "")
	}

	fullURL := gatewayBase + pathVal
	u, err := url.Parse(fullURL)
	if err != nil {
		return gatewayResult{}, err
	}
	var bodyObj map[string]interface{}

	if style == "params" {
		sign, ts, nonce := fresh(payload)
		q := u.Query()
		for k, v := range pickScalars(payload) {
			q.Set(k, scalarString(v))
		}
		q.Set("sign", sign)
		q.Set("ts", ts)
		q.Set("nonce", nonce)
		u.RawQuery = q.Encode()
		sign2, ts2, nonce2 := fresh(payload)
		bodyObj = map[string]interface{}{"sign": sign2, "ts": ts2, "nonce": nonce2}
	} else if style == "body" {
		sign, ts, nonce := fresh(payload)
		bodyObj = map[string]interface{}{}
		for k, v := range payload {
			bodyObj[k] = v
		}
		bodyObj["sign"] = sign
		bodyObj["ts"] = ts
		bodyObj["nonce"] = nonce
	} else { // plain
		bodyObj = map[string]interface{}{}
		for k, v := range payload {
			bodyObj[k] = v
		}
	}

	bodyBytes, err := marshalJSONNoEscape(bodyObj)
	if err != nil {
		return gatewayResult{}, err
	}

	req, err := http.NewRequestWithContext(context.Background(), http.MethodPost, u.String(), bytes.NewReader(bodyBytes))
	if err != nil {
		return gatewayResult{}, err
	}
	req.Header.Set("APPID", appID)
	req.Header.Set("PlatformType", "APP_WECHAT")
	req.Header.Set("Content-Type", "application/json;;charset=utf-8")
	req.Header.Set("OrgCode", orgCode)
	req.Header.Set("Accept", "*/*")
	if token != "" {
		req.Header.Set("Authorization", token)
	}

	client := &http.Client{
		Timeout: 20 * time.Second,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			return http.ErrUseLastResponse // redirect: manual
		},
	}
	resp, err := client.Do(req)
	if err != nil {
		return gatewayResult{Status: 0, Body: `{"code":"NETWORK_ERROR","msg":"连接元气e站服务器失败，请检查网络后重试","success":false}`}, nil
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 200001))
	if err != nil {
		return gatewayResult{Status: 0, Body: `{"code":"NETWORK_ERROR","msg":"连接元气e站服务器失败，请检查网络后重试","success":false}`}, nil
	}
	body := truncateRunes(string(raw), 200000)
	if strings.Contains(pathVal, "createRanCode") && strings.Contains(body, `"success":true`) {
		if OnWaterCodeSuccess != nil {
			go OnWaterCodeSuccess()
		}
	}
	return gatewayResult{Status: resp.StatusCode, Body: body}, nil
}

func truncateRunes(s string, n int) string {
	r := []rune(s)
	if len(r) > n {
		return string(r[:n])
	}
	return s
}

// marshalJSONNoEscape：对齐 Node JSON.stringify（不转义 < > &，非 ASCII 原样输出）。
func marshalJSONNoEscape(v interface{}) ([]byte, error) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		return nil, err
	}
	return bytes.TrimRight(buf.Bytes(), "\n"), nil
}

func writeJSON(w http.ResponseWriter, status int, v interface{}) {
	b, err := marshalJSONNoEscape(v)
	if err != nil {
		w.WriteHeader(500)
		return
	}
	w.Header().Set("content-type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_, _ = w.Write(b)
}

var mimeTypes = map[string]string{
	".html":  "text/html; charset=utf-8",
	".js":    "text/javascript; charset=utf-8",
	".css":   "text/css; charset=utf-8",
	".json":  "application/json; charset=utf-8",
	".png":   "image/png",
	".jpg":   "image/jpeg",
	".jpeg":  "image/jpeg",
	".gif":   "image/gif",
	".webp":  "image/webp",
	".svg":   "image/svg+xml",
	".ico":   "image/x-icon",
	".woff":  "font/woff",
	".woff2": "font/woff2",
	".txt":   "text/plain; charset=utf-8",
}

func serveStatic(w http.ResponseWriter, r *http.Request) {
	// 对齐 Node decodeURIComponent：非法 % 转义会抛错 -> 外层 500。
	rawPath := r.URL.EscapedPath()
	pathname, err := url.PathUnescape(rawPath)
	if err != nil {
		writeJSON(w, 500, map[string]interface{}{"error": "URI malformed"})
		return
	}
	if pathname == "/" {
		pathname = "/index.html"
	}
	// 防目录穿越：与 Node normalize(join(PUBLIC_DIR, pathname)) + startsWith 相同语义。
	clean := path.Clean("/public" + pathname)
	if !strings.HasPrefix(clean, "/public") {
		w.Header().Set("content-type", "text/plain; charset=utf-8")
		w.WriteHeader(403)
		_, _ = w.Write([]byte("Forbidden"))
		return
	}
	data, err := fs.ReadFile(publicFS, strings.TrimPrefix(clean, "/"))
	if err != nil {
		// SPA 兜底：未知路径返回首页。
		data, err = fs.ReadFile(publicFS, "public/index.html")
		if err != nil {
			w.Header().Set("content-type", "text/plain; charset=utf-8")
			w.WriteHeader(404)
			_, _ = w.Write([]byte("Not Found"))
			return
		}
		w.Header().Set("content-type", mimeTypes[".html"])
		w.Header().Set("cache-control", "no-cache")
		w.WriteHeader(200)
		if r.Method != http.MethodHead {
			_, _ = w.Write(data)
		}
		return
	}
	ext := strings.ToLower(path.Ext(clean))
	ct, ok := mimeTypes[ext]
	if !ok {
		ct = "application/octet-stream"
	}
	w.Header().Set("content-type", ct)
	if pathname == "/index.html" {
		w.Header().Set("cache-control", "no-cache")
	} else {
		w.Header().Set("cache-control", "public, max-age=86400")
	}
	w.WriteHeader(200)
	if r.Method != http.MethodHead {
		_, _ = w.Write(data)
	}
}

func handleActions(w http.ResponseWriter, r *http.Request) {
	// 对齐 Node readBody：超过 1MB -> 500 {"error":"请求过大"}。
	limited := io.LimitReader(r.Body, 1024*1024+1)
	raw, err := io.ReadAll(limited)
	if err != nil || len(raw) > 1024*1024 {
		writeJSON(w, 500, map[string]interface{}{"error": "请求过大"})
		return
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var parsed map[string]interface{}
	if err := dec.Decode(&parsed); err != nil {
		writeJSON(w, 400, map[string]interface{}{"error": "请求格式不正确"})
		return
	}
	action, _ := parsed["action"].(string)
	if action != "gateway" {
		writeJSON(w, 404, map[string]interface{}{"error": "不支持的操作"})
		return
	}
	args, _ := parsed["args"].(map[string]interface{})
	if args == nil {
		args = map[string]interface{}{}
	}
	res, err := gateway(args, nil)
	if err != nil {
		writeJSON(w, 500, map[string]interface{}{"error": err.Error()})
		return
	}
	writeJSON(w, 200, map[string]interface{}{"data": map[string]interface{}{"status": res.Status, "body": res.Body}})
}

// newHandler 返回路由表：静态文件 + /actions，另加启动页与 logo（仅本 exe 用）。
func newHandler(port int, portFallback bool) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/actions", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			w.Header().Set("content-type", "text/plain; charset=utf-8")
			w.WriteHeader(405)
			_, _ = w.Write([]byte("Method Not Allowed"))
			return
		}
		handleActions(w, r)
	})
	mux.HandleFunc("/__splash", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("content-type", "text/html; charset=utf-8")
		w.Header().Set("cache-control", "no-cache")
		w.WriteHeader(200)
		_, _ = w.Write([]byte(splashHTML(port, portFallback)))
	})
	mux.HandleFunc("/__logo.png", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("content-type", "image/png")
		w.Header().Set("cache-control", "public, max-age=86400")
		w.WriteHeader(200)
		_, _ = w.Write(logoPNG)
	})
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			w.Header().Set("content-type", "text/plain; charset=utf-8")
			w.WriteHeader(405)
			_, _ = w.Write([]byte("Method Not Allowed"))
			return
		}
		serveStatic(w, r)
	})
	return mux
}

// startServer 在 127.0.0.1 上从 8080 起顺延找空闲端口，最多试到 8090。
// 返回实际端口与是否发生顺延。
func startServer() (port int, fallback bool, err error) {
	for p := 8080; p <= 8090; p++ {
		ln, lerr := net.Listen("tcp", "127.0.0.1:"+strconv.Itoa(p))
		if lerr != nil {
			continue
		}
		srv := &http.Server{Handler: newHandler(p, p != 8080)}
		go func() { _ = srv.Serve(ln) }()
		return p, p != 8080, nil
	}
	return 0, false, fmt.Errorf("8080-8090 端口均被占用")
}
