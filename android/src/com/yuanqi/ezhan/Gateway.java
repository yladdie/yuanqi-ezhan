// 网关转发：与 exe/server.go 的 gateway() 逐行对应。
//   路径只允许 /app/...、/operator/... 或 /dsoporder/...（v20：钱包支付轮询
//   /dsoporder/... 支付结果，与 exe/server.go 白名单同步放宽）；三种风格 plain / body / params；
//   请求头与 exe/server.go 完全一致；超时 20 秒；网络异常返回 status 0。
package com.yuanqi.ezhan;

import java.io.ByteArrayOutputStream;
import java.io.IOException;
import java.io.InputStream;
import java.io.OutputStream;
import java.net.HttpURLConnection;
import java.net.URL;
import java.net.URLEncoder;
import java.nio.charset.StandardCharsets;
import java.util.LinkedHashMap;
import java.util.Map;
import java.util.regex.Pattern;

public final class Gateway {
    private Gateway() {}

    // 网关地址 / 应用标识 / 组织标识：使用前按下面说明填入真实值。
    //   GATEWAY_BASE：元气e站网关的完整基础地址，形如 https://<网关域名>/<路径前缀>，
    //     来自官方小程序的请求地址；请求路径（如 /app/app/login）会拼在它后面。
    //   APP_ID：官方小程序的 appid（微信小程序标识）。
    //   ORG_CODE：学校/组织在元气e站平台的组织编码。
    //   这三个值都是公开仓库里不能留真实值的配置：网关地址和 appid/orgCode
    //   一旦公开，等于公开了本应用对接的后端入口与学校标识；盐轮换、接口
    //   限流或封禁的风险与 Signer.java 文件头的说明相同。本地构建前替换
    //   成真实值，绝不要把填了真实值的源码提交回公开仓库。
    //   （原内部版把这三个值异或编码存放；公开版改用明文占位常量——
    //   编码只是障眼法，防不住反编译，真正起作用的是不把真实值放进仓库。）
    private static final String GATEWAY_BASE = "https://YOUR_GATEWAY_HOST/YOUR_GATEWAY_PATH";
    private static final String APP_ID = "YOUR_APP_ID";
    private static final String ORG_CODE = "YOUR_ORG_CODE";
    public static final int TIMEOUT_MS = 20000;
    public static final int MAX_BODY_CHARS = 200000;

    static String base() {
        return GATEWAY_BASE;
    }

    static String appId() {
        return APP_ID;
    }

    static String orgCode() {
        return ORG_CODE;
    }

    private static final Pattern PATH_RE =
            Pattern.compile("^/(app|operator|dsoporder)/[A-Za-z0-9/._-]+$");

    /** 构造好的待发请求（可测试，不触网）。 */
    public static final class Request {
        public final String url;
        public final String bodyJson;
        public final Map<String, String> headers;
        Request(String url, String bodyJson, Map<String, String> headers) {
            this.url = url;
            this.bodyJson = bodyJson;
            this.headers = headers;
        }
    }

    /** 校验 + 构造请求。与 exe/server.go 的 gateway() 前半段对应。 */
    public static Request buildRequest(Map<String, Object> args,
                                       String fixedTs, String fixedNonce) {
        Object pathObj = args == null ? null : args.get("path");
        String path = pathObj == null ? "" : String.valueOf(pathObj);
        Object styleObj = args == null ? null : args.get("style");
        String style = styleObj == null ? "body" : String.valueOf(styleObj);
        Object payloadObj = args == null ? null : args.get("payload");
        Object tokenObj = args == null ? null : args.get("token");

        if (!PATH_RE.matcher(path).matches() || path.length() > 200) {
            throw new IllegalArgumentException("请求路径不正确");
        }
        if (!"plain".equals(style) && !"body".equals(style) && !"params".equals(style)) {
            throw new IllegalArgumentException("请求方式不正确");
        }
        if (!(payloadObj instanceof Map)) {
            throw new IllegalArgumentException("请求内容不正确");
        }
        @SuppressWarnings("unchecked")
        Map<String, Object> payload = (Map<String, Object>) payloadObj;
        String token = null;
        if (tokenObj != null) {
            if (!(tokenObj instanceof String) || ((String) tokenObj).length() > 8192) {
                throw new IllegalArgumentException("登录凭证不正确");
            }
            token = (String) tokenObj;
        }

        StringBuilder url = new StringBuilder(base()).append(path);
        Map<String, Object> bodyObj;

        if ("params".equals(style)) {
            Map<String, String> queryFields = Signer.freshSignFields(payload, fixedTs, fixedNonce);
            StringBuilder query = new StringBuilder();
            for (Map.Entry<String, Object> e : Signer.pickScalars(payload).entrySet()) {
                appendQuery(query, e.getKey(), Signer.scalarToString(e.getValue()));
            }
            appendQuery(query, "sign", queryFields.get("sign"));
            appendQuery(query, "ts", queryFields.get("ts"));
            appendQuery(query, "nonce", queryFields.get("nonce"));
            url.append('?').append(query);
            Map<String, String> bodyFields = Signer.freshSignFields(payload, fixedTs, fixedNonce);
            bodyObj = new LinkedHashMap<String, Object>();
            bodyObj.put("sign", bodyFields.get("sign"));
            bodyObj.put("ts", bodyFields.get("ts"));
            bodyObj.put("nonce", bodyFields.get("nonce"));
        } else if ("body".equals(style)) {
            Map<String, String> fields = Signer.freshSignFields(payload, fixedTs, fixedNonce);
            bodyObj = new LinkedHashMap<String, Object>(payload);
            bodyObj.put("sign", fields.get("sign"));
            bodyObj.put("ts", fields.get("ts"));
            bodyObj.put("nonce", fields.get("nonce"));
        } else {
            bodyObj = new LinkedHashMap<String, Object>(payload);
        }

        Map<String, String> headers = new LinkedHashMap<String, String>();
        headers.put("APPID", appId());
        headers.put("PlatformType", "APP_WECHAT");
        headers.put("Content-Type", "application/json;;charset=utf-8");
        headers.put("OrgCode", orgCode());
        headers.put("Accept", "*/*");
        if (token != null && !token.isEmpty()) headers.put("Authorization", token);

        return new Request(url.toString(), Json.stringify(bodyObj), headers);
    }

    public static Request buildRequest(Map<String, Object> args) {
        return buildRequest(args, null, null);
    }

    private static void appendQuery(StringBuilder query, String key, String value) {
        try {
            if (query.length() > 0) query.append('&');
            // 与 Node URLSearchParams 一致：空格编为 +，* - . _ 不编码，~ 编为 %7E。
            query.append(URLEncoder.encode(key, "UTF-8"))
                 .append('=')
                 .append(URLEncoder.encode(value, "UTF-8"));
        } catch (IOException e) {
            throw new IllegalStateException(e); // UTF-8 恒可用
        }
    }

    /**
     * 执行一次网关调用，返回 {status, body}（body 为字符串）。
     * 网络异常时返回 status 0 + NETWORK_ERROR，与 exe/server.go 一致。
     */
    public static Map<String, Object> gateway(Map<String, Object> args) {
        Request req = buildRequest(args);
        HttpURLConnection conn = null;
        try {
            conn = (HttpURLConnection) new URL(req.url).openConnection();
            conn.setRequestMethod("POST");
            conn.setInstanceFollowRedirects(false);
            conn.setConnectTimeout(TIMEOUT_MS);
            conn.setReadTimeout(TIMEOUT_MS);
            conn.setDoOutput(true);
            for (Map.Entry<String, String> h : req.headers.entrySet()) {
                conn.setRequestProperty(h.getKey(), h.getValue());
            }
            byte[] bodyBytes = req.bodyJson.getBytes(StandardCharsets.UTF_8);
            conn.setFixedLengthStreamingMode(bodyBytes.length);
            OutputStream out = conn.getOutputStream();
            try {
                out.write(bodyBytes);
            } finally {
                out.close();
            }
            int status = conn.getResponseCode();
            InputStream in = status >= 400 ? conn.getErrorStream() : conn.getInputStream();
            String text = in == null ? "" : readAll(in);
            if (text.length() > MAX_BODY_CHARS) text = text.substring(0, MAX_BODY_CHARS);
            Map<String, Object> result = new LinkedHashMap<String, Object>();
            result.put("status", status);
            result.put("body", text);
            return result;
        } catch (Exception e) {
            Map<String, Object> result = new LinkedHashMap<String, Object>();
            result.put("status", 0);
            Map<String, Object> err = new LinkedHashMap<String, Object>();
            err.put("code", "NETWORK_ERROR");
            err.put("msg", "连接元气e站服务器失败，请检查网络后重试");
            err.put("success", Boolean.FALSE);
            result.put("body", Json.stringify(err));
            return result;
        } finally {
            if (conn != null) conn.disconnect();
        }
    }

    static String readAll(InputStream in) throws IOException {
        ByteArrayOutputStream buf = new ByteArrayOutputStream();
        byte[] tmp = new byte[8192];
        int n;
        while ((n = in.read(tmp)) != -1) buf.write(tmp, 0, n);
        return new String(buf.toByteArray(), StandardCharsets.UTF_8);
    }
}
