// 测试专用 CONNECT 中转：Java 的 HttpURLConnection 无法直接通过本机认证代理
// 做 CONNECT 隧道（doTunneling0 抛 NoSuchElementException，见 NOTES.md 的
// sdkmanager 同款问题）。本脚本只在 Linux 测试时用：接收 Java 发来的无认证
// CONNECT，再用 Node 经环境变量里的上游代理完成隧道并透传字节。
// 真机 apk 不走任何代理，不用这个脚本。
import net from "node:net";

const upstream = new URL(process.env.HTTPS_PROXY || process.env.https_proxy || "");
const listenPort = Number(process.argv[2] || 18080);
const auth = upstream.username
  ? "Basic " + Buffer.from(decodeURIComponent(upstream.username) + ":" + decodeURIComponent(upstream.password)).toString("base64")
  : null;

const server = net.createServer((client) => {
  let buf = Buffer.alloc(0);
  let target = null;
  client.on("data", (chunk) => {
    if (target) { target.write(chunk); return; }
    buf = Buffer.concat([buf, chunk]);
    const idx = buf.indexOf("\r\n\r\n");
    if (idx < 0) return;
    const head = buf.slice(0, idx).toString("utf8");
    console.log("GOT CONNECT HEAD: " + JSON.stringify(head));
    const rest = buf.slice(idx + 4);
    const m = head.match(/^CONNECT ([^ ]+) HTTP\/1\.[01]/);
    if (!m) { client.end("HTTP/1.1 400 Bad Request\r\n\r\n"); return; }
    const [host, port] = m[1].split(":");
    const up = net.connect(Number(upstream.port), upstream.hostname, () => {
      up.write(`CONNECT ${host}:${port} HTTP/1.1\r\nHost: ${host}:${port}\r\n${auth ? "Proxy-Authorization: " + auth + "\r\n" : ""}\r\n`);
    });
    let upBuf = Buffer.alloc(0);
    let established = false;
    up.on("data", (c) => {
      if (established) { client.write(c); return; }
      upBuf = Buffer.concat([upBuf, c]);
      const i = upBuf.indexOf("\r\n\r\n");
      if (i < 0) return;
      const statusLine = upBuf.slice(0, i).toString("utf8").split("\r\n")[0];
      console.log("UPSTREAM STATUS: " + JSON.stringify(statusLine));
      if (!/^HTTP\/1\.[01] 200/.test(statusLine)) {
        client.end("HTTP/1.1 502 Bad Gateway\r\n\r\n");
        up.destroy();
        return;
      }
      established = true;
      target = up;
      client.write("HTTP/1.1 200 Connection Established\r\n\r\n");
      const leftover = upBuf.slice(i + 4);
      if (leftover.length) client.write(leftover);
      if (rest.length) up.write(rest);
      // 后续字节由外层两个 data 处理器按 target/established 状态转发，不再重复注册
    });
    up.on("error", () => client.end("HTTP/1.1 502 Bad Gateway\r\n\r\n"));
    client.on("error", () => up.destroy());
    up.on("close", () => client.end());
    client.on("close", () => up.destroy());
  });
  client.on("error", () => {});
});
server.listen(listenPort, "127.0.0.1", () => console.log("SHIM LISTENING " + listenPort));
