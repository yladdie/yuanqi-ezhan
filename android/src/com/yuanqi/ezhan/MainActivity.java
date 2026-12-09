// 单 Activity：启动内嵌本机服务，WebView 打开它。前端一行代码不用改。
package com.yuanqi.ezhan;

import android.app.Activity;
import android.os.Bundle;
import android.webkit.WebSettings;
import android.webkit.WebView;
import android.webkit.WebViewClient;

import java.io.ByteArrayOutputStream;
import java.io.IOException;
import java.io.InputStream;

public class MainActivity extends Activity {
    private LocalServer server;
    private WebView webView;
    private ExportBridge exportBridge;

    @Override
    protected void onCreate(Bundle savedInstanceState) {
        super.onCreate(savedInstanceState);

        server = new LocalServer(new LocalServer.AssetLoader() {
            @Override
            public byte[] load(String path) throws IOException {
                InputStream in = null;
                try {
                    in = getAssets().open(path);
                    return readAll(in);
                } catch (IOException e) {
                    return null; // 不存在：调用方做 SPA 兜底
                } finally {
                    if (in != null) {
                        try { in.close(); } catch (IOException ignored) {}
                    }
                }
            }
        });
        int port = LocalServer.FIRST_PORT;
        try {
            port = server.start();
        } catch (IOException e) {
            // 服务起不来也继续：页面会显示连接失败，而不是闪退
        }

        webView = new WebView(this);
        WebSettings settings = webView.getSettings();
        settings.setJavaScriptEnabled(true);
        settings.setDomStorageEnabled(true);
        settings.setAllowFileAccess(false);
        settings.setAllowContentAccess(false);
        webView.setWebViewClient(new WebViewClient());
        // 导出 Excel 桥接：前端调 window.YuanqiEzhan.saveCsv(filename, csvText)。
        // 这里只挂桥对象，不申请任何权限；权限只在用户点导出、且系统版本需要时才申请。
        exportBridge = new ExportBridge(this, webView);
        webView.addJavascriptInterface(exportBridge, "YuanqiEzhan");
        setContentView(webView);
        webView.loadUrl("http://127.0.0.1:" + port + "/");
    }

    @Override
    public void onRequestPermissionsResult(int requestCode, String[] permissions, int[] grantResults) {
        super.onRequestPermissionsResult(requestCode, permissions, grantResults);
        // 只转发给导出桥接（处理“导出时申请存储权限”的结果），不做其他权限处理
        if (exportBridge != null) exportBridge.onRequestPermissionsResult(requestCode, permissions, grantResults);
    }

    @Override
    public void onBackPressed() {
        if (webView != null && webView.canGoBack()) {
            webView.goBack();
        } else {
            super.onBackPressed();
        }
    }

    @Override
    protected void onDestroy() {
        if (webView != null) webView.destroy();
        if (server != null) server.stop();
        super.onDestroy();
    }

    private static byte[] readAll(InputStream in) throws IOException {
        ByteArrayOutputStream buf = new ByteArrayOutputStream();
        byte[] tmp = new byte[8192];
        int n;
        while ((n = in.read(tmp)) != -1) buf.write(tmp, 0, n);
        return buf.toByteArray();
    }
}
