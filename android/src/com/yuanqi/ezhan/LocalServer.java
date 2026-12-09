// 内嵌本机 HTTP 服务：与 exe/server.go 的行为对应。
//   GET / HEAD  -> assets 里的静态文件（未知路径兜底返回 index.html）；
//   POST /actions -> {action:"gateway", args} 转发网关，返回 {data:{status,body}}；
//   其他 -> 405。只监听 127.0.0.1，端口 8080 起依次尝试。
package com.yuanqi.ezhan;

import java.io.ByteArrayOutputStream;
import java.io.IOException;
import java.io.InputStream;
import java.io.OutputStream;
import java.net.InetAddress;
import java.net.ServerSocket;
import java.net.Socket;
import java.nio.charset.StandardCharsets;
import java.util.HashMap;
import java.util.LinkedHashMap;
import java.util.Map;

public final class LocalServer {
    /** 静态文件来源：Android 上读 assets，Linux 测试时读目录。 */
    public interface AssetLoader {
        /** 返回文件字节；不存在返回 null。path 如 "index.html"、"assets/index-xxx.js"。 */
        byte[] load(String path) throws IOException;
    }

    public static final int FIRST_PORT = 8080;
    public static final int LAST_PORT = 8089;
    private static final int MAX_BODY_BYTES = 1024 * 1024;

    private static final Map<String, String> MIME = new HashMap<String, String>();
    static {
        MIME.put(".html", "text/html; charset=utf-8");
        MIME.put(".js", "text/javascript; charset=utf-8");
        MIME.put(".css", "text/css; charset=utf-8");
        MIME.put(".json", "application/json; charset=utf-8");
        MIME.put(".png", "image/png");
        MIME.put(".jpg", "image/jpeg");
        MIME.put(".jpeg", "image/jpeg");
        MIME.put(".gif", "image/gif");
        MIME.put(".webp", "image/webp");
        MIME.put(".svg", "image/svg+xml");
        MIME.put(".ico", "image/x-icon");
        MIME.put(".woff", "font/woff");
        MIME.put(".woff2", "font/woff2");
        MIME.put(".txt", "text/plain; charset=utf-8");
    }

    private final AssetLoader assets;
    private ServerSocket serverSocket;
    private Thread acceptThread;
    private volatile boolean running;
    private int port = -1;

    public LocalServer(AssetLoader assets) {
        this.assets = assets;
    }

    /** 绑定 127.0.0.1:8080（占用则依次试到 8089），返回实际端口。 */
    public synchronized int start() throws IOException {
        IOException last = null;
        for (int p = FIRST_PORT; p <= LAST_PORT; p++) {
            try {
                serverSocket = new ServerSocket(p, 50, InetAddress.getByName("127.0.0.1"));
                port = p;
                break;
            } catch (IOException e) {
                last = e;
            }
        }
        if (serverSocket == null) throw last;
        running = true;
        acceptThread = new Thread(new Runnable() {
            @Override public void run() { acceptLoop(); }
        }, "local-server");
        acceptThread.setDaemon(true);
        acceptThread.start();
        return port;
    }

    public synchronized void stop() {
        running = false;
        try {
            if (serverSocket != null) serverSocket.close();
        } catch (IOException ignored) {}
    }

    public int getPort() { return port; }

    private void acceptLoop() {
        while (running) {
            try {
                final Socket socket = serverSocket.accept();
                Thread t = new Thread(new Runnable() {
                    @Override public void run() { handle(socket); }
                }, "conn");
                t.setDaemon(true);
                t.start();
            } catch (IOException e) {
                if (running) {
                    try { Thread.sleep(100); } catch (InterruptedException ignored) {}
                }
            }
        }
    }

    private void handle(Socket socket) {
        try {
            socket.setSoTimeout(30000);
            InputStream in = socket.getInputStream();
            OutputStream out = socket.getOutputStream();
            String requestLine = readLine(in);
            if (requestLine == null || requestLine.isEmpty()) return;
            String[] parts = requestLine.split(" ");
            if (parts.length < 2) {
                writeText(out, 400, "text/plain; charset=utf-8", "Bad Request", true);
                return;
            }
            String method = parts[0];
            String rawTarget = parts[1];
            Map<String, String> headers = new HashMap<String, String>();
            String line;
            while ((line = readLine(in)) != null && !line.isEmpty()) {
                int colon = line.indexOf(':');
                if (colon > 0) {
                    headers.put(line.substring(0, colon).trim().toLowerCase(),
                            line.substring(colon + 1).trim());
                }
            }
            byte[] body = new byte[0];
            if ("POST".equalsIgnoreCase(method) || "PUT".equalsIgnoreCase(method)) {
                int len = 0;
                try { len = Integer.parseInt(headers.get("content-length")); } catch (Exception ignored) {}
                if (len < 0 || len > MAX_BODY_BYTES) {
                    writeText(out, 413, "text/plain; charset=utf-8", "Request Too Large", true);
                    return;
                }
                body = readExact(in, len);
            }
            String path = rawTarget.split("\\?", 2)[0];
            try {
                path = java.net.URLDecoder.decode(path, "UTF-8");
            } catch (Exception ignored) {}

            if ("POST".equalsIgnoreCase(method) && "/actions".equals(path)) {
                handleActions(out, body);
            } else if ("GET".equalsIgnoreCase(method) || "HEAD".equalsIgnoreCase(method)) {
                boolean head = "HEAD".equalsIgnoreCase(method);
                serveStatic(out, path, head);
            } else {
                writeText(out, 405, "text/plain; charset=utf-8", "Method Not Allowed", true);
            }
        } catch (Exception ignored) {
            // 连接层异常：直接关闭，不影响其他请求
        } finally {
            try { socket.close(); } catch (IOException ignored) {}
        }
    }

    private void handleActions(OutputStream out, byte[] body) throws IOException {
        Object parsed;
        try {
            parsed = Json.parse(new String(body, StandardCharsets.UTF_8));
        } catch (Exception e) {
            writeJson(out, 400, errorJson("请求格式不正确"));
            return;
        }
        if (!(parsed instanceof Map) || !"gateway".equals(((Map<?, ?>) parsed).get("action"))) {
            writeJson(out, 404, errorJson("不支持的操作"));
            return;
        }
        Object argsObj = ((Map<?, ?>) parsed).get("args");
        @SuppressWarnings("unchecked")
        Map<String, Object> args = argsObj instanceof Map
                ? (Map<String, Object>) argsObj : new LinkedHashMap<String, Object>();
        try {
            Map<String, Object> data = Gateway.gateway(args);
            Map<String, Object> resp = new LinkedHashMap<String, Object>();
            resp.put("data", data);
            writeJson(out, 200, Json.stringify(resp));
        } catch (IllegalArgumentException e) {
            writeJson(out, 500, errorJson(e.getMessage()));
        } catch (Exception e) {
            writeJson(out, 500, errorJson("服务器内部错误"));
        }
    }

    private static String errorJson(String msg) {
        Map<String, Object> m = new LinkedHashMap<String, Object>();
        m.put("error", msg);
        return Json.stringify(m);
    }

    private void serveStatic(OutputStream out, String pathname, boolean head) throws IOException {
        if ("/".equals(pathname)) pathname = "/index.html";
        // 防目录穿越：只允许 assets 内的相对路径
        String assetPath = pathname.startsWith("/") ? pathname.substring(1) : pathname;
        if (assetPath.contains("..") || assetPath.contains("\\")) {
            writeText(out, 403, "text/plain; charset=utf-8", "Forbidden", !head);
            return;
        }
        byte[] data = null;
        try {
            data = assets.load(assetPath);
        } catch (IOException ignored) {}
        if (data == null) {
            // 单页应用兜底：未知路径返回首页（与 exe/server.go 一致）
            try {
                data = assets.load("index.html");
            } catch (IOException ignored) {}
            if (data == null) {
                writeText(out, 404, "text/plain; charset=utf-8", "Not Found", !head);
                return;
            }
            writeBytes(out, 200, MIME.get(".html"), "no-cache", data, head);
            return;
        }
        String ext = "";
        int dot = assetPath.lastIndexOf('.');
        if (dot >= 0) ext = assetPath.substring(dot).toLowerCase();
        String mime = MIME.get(ext);
        if (mime == null) mime = "application/octet-stream";
        String cache = "/index.html".equals(pathname) ? "no-cache" : "public, max-age=86400";
        writeBytes(out, 200, mime, cache, data, head);
    }

    private static void writeJson(OutputStream out, int status, String json) throws IOException {
        writeBytes(out, status, "application/json; charset=utf-8", null,
                json.getBytes(StandardCharsets.UTF_8), false);
    }

    private static void writeText(OutputStream out, int status, String mime,
                                  String text, boolean withBody) throws IOException {
        writeBytes(out, status, mime, null,
                text.getBytes(StandardCharsets.UTF_8), !withBody);
    }

    private static void writeBytes(OutputStream out, int status, String mime,
                                   String cacheControl, byte[] data, boolean head)
            throws IOException {
        StringBuilder h = new StringBuilder();
        h.append("HTTP/1.1 ").append(status).append(' ').append(reason(status)).append("\r\n");
        h.append("Content-Type: ").append(mime).append("\r\n");
        if (cacheControl != null) h.append("Cache-Control: ").append(cacheControl).append("\r\n");
        h.append("Content-Length: ").append(data.length).append("\r\n");
        h.append("Connection: close\r\n\r\n");
        out.write(h.toString().getBytes(StandardCharsets.UTF_8));
        if (!head) out.write(data);
        out.flush();
    }

    private static String reason(int status) {
        switch (status) {
            case 200: return "OK";
            case 400: return "Bad Request";
            case 403: return "Forbidden";
            case 404: return "Not Found";
            case 405: return "Method Not Allowed";
            case 413: return "Request Entity Too Large";
            case 500: return "Internal Server Error";
            default: return "";
        }
    }

    private static String readLine(InputStream in) throws IOException {
        ByteArrayOutputStream buf = new ByteArrayOutputStream();
        int b;
        boolean gotCr = false;
        while ((b = in.read()) != -1) {
            if (b == '\r') { gotCr = true; continue; }
            if (b == '\n') break;
            if (gotCr) { buf.write('\r'); gotCr = false; }
            buf.write(b);
        }
        if (b == -1 && buf.size() == 0 && !gotCr) return null;
        return new String(buf.toByteArray(), StandardCharsets.UTF_8);
    }

    private static byte[] readExact(InputStream in, int len) throws IOException {
        byte[] data = new byte[len];
        int off = 0;
        while (off < len) {
            int n = in.read(data, off, len - off);
            if (n == -1) break;
            off += n;
        }
        if (off < len) {
            byte[] trimmed = new byte[off];
            System.arraycopy(data, 0, trimmed, 0, off);
            return trimmed;
        }
        return data;
    }
}
