// 对照测试：固定 ts/nonce，Go 版签名/请求与 Node 版逐字节比对。
// Node 期望值由 test/sign-expect.mjs 生成。注意：公开仓库里的
// test/sign-expect.json 是用占位盐（YOUR_SIGN_SALT）算出来的，
// 只与同样填了占位值的 secrets.go 配对，用于验证签名逻辑本身；
// 填了真实值之后，请用真实盐重新生成期望文件再跑测试
// （见 test/sign-expect.mjs 开头的说明）。
package main

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

func fixedSign(payload map[string]interface{}) (string, string, string) {
	s, ts, n := signFields(payload, "1700000000000", "0.123456789")
	return s, ts, n
}

type captured struct {
	method string
	path   string
	query  url.Values
	header http.Header
	body   string
}

func TestGatewayMatchesNode(t *testing.T) {
	expectRaw, err := os.ReadFile("test/sign-expect.json")
	if err != nil {
		t.Fatalf("先运行 node test/sign-expect.mjs 生成期望文件: %v", err)
	}
	var expect map[string]struct {
		Sign  string                 `json:"sign"`
		Query map[string]interface{} `json:"query"`
		Body  map[string]interface{} `json:"body"`
	}
	if err := json.Unmarshal(expectRaw, &expect); err != nil {
		t.Fatal(err)
	}

	payload := map[string]interface{}{
		"memberId": "2023001234",
		"orgId":    "YOUR_ORG_CODE",
		"pageNum":  json.Number("1"),
		"flag":     true,
		"nested":   map[string]interface{}{"x": 1},
		"arr":      []interface{}{1, 2},
	}

	for _, style := range []string{"body", "params", "plain"} {
		var cap captured
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			b, _ := io.ReadAll(r.Body)
			cap = captured{method: r.Method, path: r.URL.Path, query: r.URL.Query(), header: r.Header, body: string(b)}
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"success":true,"data":{}}`))
		}))
		old := gatewayBase
		gatewayBase = srv.URL
		res, err := gateway(map[string]interface{}{
			"path": "/app/api/uwc/base/createRanCode", "style": style, "payload": payload, "token": "tok123",
		}, fixedSign)
		gatewayBase = old
		srv.Close()
		if err != nil {
			t.Fatalf("style %s: %v", style, err)
		}
		if res.Status != 200 || res.Body != `{"success":true,"data":{}}` {
			t.Fatalf("style %s: 返回异常 %+v", style, res)
		}
		if cap.method != "POST" {
			t.Fatalf("style %s: 方法 %s", style, cap.method)
		}
		if cap.header.Get("APPID") != appID || cap.header.Get("PlatformType") != "APP_WECHAT" ||
			cap.header.Get("Content-Type") != "application/json;;charset=utf-8" ||
			cap.header.Get("OrgCode") != orgCode || cap.header.Get("Accept") != "*/*" ||
			cap.header.Get("Authorization") != "tok123" {
			t.Fatalf("style %s: 请求头不一致 %+v", style, cap.header)
		}
		exp := expect[style]
		if style == "params" {
			for k, v := range exp.Query {
				want := strings.Trim(jsonString(v), `"`)
				if f, ok := v.(float64); ok {
					want = strconv.FormatFloat(f, 'g', -1, 64)
				}
				if cap.query.Get(k) != want {
					t.Fatalf("style params: query %s Go=%q Node=%q", k, cap.query.Get(k), want)
				}
			}
			if cap.query.Get("sign") != exp.Sign {
				t.Fatalf("style params: query sign Go=%s Node=%s", cap.query.Get("sign"), exp.Sign)
			}
		}
		var gotBody map[string]interface{}
		if err := json.Unmarshal([]byte(cap.body), &gotBody); err != nil {
			t.Fatalf("style %s: body 不是 JSON: %v", style, err)
		}
		// 逐字段比对 body（含 sign/ts/nonce；plain 风格无签名）。
		for k, v := range exp.Body {
			gv, ok := gotBody[k]
			if !ok {
				t.Fatalf("style %s: body 缺字段 %s", style, k)
			}
			if strings.TrimSpace(jsonString(gv)) != strings.TrimSpace(jsonString(v)) {
				t.Fatalf("style %s: body 字段 %s Go=%v Node=%v", style, k, gv, v)
			}
		}
		if len(gotBody) != len(exp.Body) {
			t.Fatalf("style %s: body 字段数 Go=%d Node=%d", style, len(gotBody), len(exp.Body))
		}
	}
}

func jsonString(v interface{}) string {
	b, _ := json.Marshal(v)
	return string(b)
}

func TestStaticServing(t *testing.T) {
	h := newHandler(8080, false)
	get := func(method, target string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, target, nil)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec
	}
	if r := get("GET", "/"); r.Code != 200 || !bytes.Contains(r.Body.Bytes(), []byte("交院元气e站")) {
		t.Fatalf("首页: %d %q", r.Code, r.Body.String()[:min(100, r.Body.Len())])
	} else if r.Header().Get("cache-control") != "no-cache" {
		t.Fatalf("首页 cache-control: %s", r.Header().Get("cache-control"))
	}
	// 资源文件名随版本变化：从首页解析出 ./assets/... 再逐个请求。
	home := get("GET", "/")
	assetRe := regexp.MustCompile(`\./assets/[A-Za-z0-9._-]+`)
	assets := assetRe.FindAllString(home.Body.String(), -1)
	if len(assets) == 0 {
		t.Fatalf("首页未找到 assets 引用")
	}
	for _, a := range assets {
		p := strings.TrimPrefix(a, ".")
		if r := get("GET", p); r.Code != 200 || r.Header().Get("cache-control") != "public, max-age=86400" {
			t.Fatalf("资源 %s: %d cache=%s", p, r.Code, r.Header().Get("cache-control"))
		}
	}
	if r := get("GET", "/不存在的路由"); r.Code != 200 || !bytes.Contains(r.Body.Bytes(), []byte("交院元气e站")) {
		t.Fatalf("SPA 兜底: %d", r.Code)
	}
	if r := get("GET", "/..%2f..%2fetc%2fpasswd"); r.Code != 403 {
		t.Fatalf("目录穿越应为 403，实际 %d", r.Code)
	}
	if r := get("HEAD", "/"); r.Code != 200 || r.Body.Len() != 0 {
		t.Fatalf("HEAD: %d body=%d", r.Code, r.Body.Len())
	}
	if r := get("PUT", "/"); r.Code != 405 {
		t.Fatalf("PUT 应为 405，实际 %d", r.Code)
	}
	// POST /actions：非法 JSON -> 400；action 非 gateway -> 404；路径非法 -> 500。
	post := func(body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest("POST", "/actions", strings.NewReader(body))
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec
	}
	if r := post("{bad"); r.Code != 400 {
		t.Fatalf("非法 JSON 应为 400，实际 %d", r.Code)
	}
	if r := post(`{"action":"x"}`); r.Code != 404 {
		t.Fatalf("未知 action 应为 404，实际 %d", r.Code)
	}
	if r := post(`{"action":"gateway","args":{"path":"/evil","style":"body","payload":{}}}`); r.Code != 500 {
		t.Fatalf("非法路径应为 500，实际 %d", r.Code)
	}
	if r := post(`{"action":"gateway","args":{"path":"/app/x","style":"nope","payload":{}}}`); r.Code != 500 {
		t.Fatalf("非法 style 应为 500，实际 %d", r.Code)
	}
}

func min(a, b int) int {
	if a < b {
		return a
	}
	return b
}
