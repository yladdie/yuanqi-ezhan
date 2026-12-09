// 导出 Excel（CSV）桥接：前端调 window.YuanqiEzhan.saveCsv(filename, csvText)
// 权限只在用户点“导出 Excel”时才申请，绝不在启动时申请。
//   Android 10+（API 29+）：MediaStore 写下载目录不需要存储权限，直接保存。
//   Android 9 及以下：写公共下载目录需要 WRITE_EXTERNAL_STORAGE，
//     没权限时先把待导出文件存下来再申请权限，用户同意后继续保存，
//     拒绝则回调 'denied'。
// 回调一律走 webView.evaluateJavascript 调 window.__yuanqiExportResult(status, message)，
// status 为 'ok' | 'denied' | 'error'。
package com.yuanqi.ezhan;

import android.app.Activity;
import android.content.ContentResolver;
import android.content.ContentValues;
import android.content.pm.PackageManager;
import android.net.Uri;
import android.os.Build;
import android.os.Environment;
import android.provider.MediaStore;
import android.webkit.JavascriptInterface;
import android.webkit.WebView;

import java.io.File;
import java.io.FileOutputStream;
import java.io.IOException;
import java.io.OutputStream;
import java.nio.charset.StandardCharsets;

public class ExportBridge {
    // 与 MainActivity 转发的 onRequestPermissionsResult 对照用
    static final int REQ_WRITE_DOWNLOADS = 0xE001;
    private static final String PERM_WRITE = android.Manifest.permission.WRITE_EXTERNAL_STORAGE;

    private final Activity activity;
    private final WebView webView;

    // 待导出的文件：权限不够时先存下来，用户同意后再继续保存
    private String pendingFilename;
    private String pendingCsv;

    public ExportBridge(Activity activity, WebView webView) {
        this.activity = activity;
        this.webView = webView;
    }

    @JavascriptInterface
    public void saveCsv(String filename, String csvText) {
        if (filename == null || filename.isEmpty()) filename = "export.csv";
        if (csvText == null) csvText = "";

        // Android 10+（API 29+）：MediaStore 写下载目录不需要存储权限，直接保存
        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.Q) {
            saveToDownloads(filename, csvText);
            return;
        }
        // Android 9 及以下：已有权限直接保存
        if (activity.checkSelfPermission(PERM_WRITE) == PackageManager.PERMISSION_GRANTED) {
            saveToDownloads(filename, csvText);
            return;
        }
        // Android 9 及以下且没权限：先把待导出文件存下来，再申请权限。
        // 权限申请只在这里发生（用户点了导出之后），启动时绝不申请。
        pendingFilename = filename;
        pendingCsv = csvText;
        activity.runOnUiThread(new Runnable() {
            @Override
            public void run() {
                activity.requestPermissions(new String[]{PERM_WRITE}, REQ_WRITE_DOWNLOADS);
            }
        });
    }

    // 由 MainActivity.onRequestPermissionsResult 转发到这里。
    // 该回调在主线程执行。
    public void onRequestPermissionsResult(int requestCode, String[] permissions, int[] grantResults) {
        if (requestCode != REQ_WRITE_DOWNLOADS) return;
        String filename = pendingFilename;
        String csv = pendingCsv;
        pendingFilename = null;
        pendingCsv = null;
        if (grantResults.length > 0 && grantResults[0] == PackageManager.PERMISSION_GRANTED) {
            // 用户同意：继续保存之前存下来的待导出文件
            if (filename != null) saveToDownloads(filename, csv == null ? "" : csv);
        } else {
            // 用户拒绝：不保存，回调 'denied'
            String msg = "用户拒绝了存储权限，文件未保存";
            try {
                if (!activity.shouldShowRequestPermissionRationale(PERM_WRITE)) {
                    // 拒绝且勾了“不再询问”（或被系统策略禁掉）：提示去系统设置里开
                    msg = "存储权限被拒绝且不再询问，请在系统设置中为本应用开启存储权限后重试";
                }
            } catch (Exception ignored) {
            }
            report("denied", msg);
        }
    }

    private void saveToDownloads(String filename, String csvText) {
        // 在 JS 桥接调用线程上做 I/O，不阻塞 UI 线程
        try {
            if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.Q) {
                saveViaMediaStore(filename, csvText);
            } else {
                saveViaFile(filename, csvText);
            }
            // 'ok' 的 message 只传纯文件名（不带“已保存到下载目录：”前缀，
            // 前端拼提示时自己加前缀；两边都加就会重复显示两次）
            report("ok", safeName(filename));
        } catch (Exception e) {
            report("error", "保存失败：" + plainReason(e));
        }
    }

    // Android 10+：MediaStore Downloads，不需要存储权限
    private void saveViaMediaStore(String filename, String csvText) throws IOException {
        ContentValues values = new ContentValues();
        values.put(MediaStore.MediaColumns.DISPLAY_NAME, safeName(filename));
        values.put(MediaStore.MediaColumns.MIME_TYPE, "text/csv");
        values.put(MediaStore.MediaColumns.RELATIVE_PATH, Environment.DIRECTORY_DOWNLOADS);
        ContentResolver resolver = activity.getContentResolver();
        Uri uri = resolver.insert(MediaStore.Downloads.EXTERNAL_CONTENT_URI, values);
        if (uri == null) throw new IOException("无法在下载目录创建文件");
        OutputStream out = null;
        try {
            out = resolver.openOutputStream(uri);
            if (out == null) throw new IOException("无法打开下载目录文件进行写入");
            // 前端传来的就是带 BOM 的 CSV 文本，按原样以 UTF-8 写盘
            out.write(csvText.getBytes(StandardCharsets.UTF_8));
            out.flush();
        } finally {
            if (out != null) {
                try { out.close(); } catch (IOException ignored) {}
            }
        }
    }

    // Android 9 及以下：直接写公共下载目录（调用前已确认有 WRITE_EXTERNAL_STORAGE 权限）
    private void saveViaFile(String filename, String csvText) throws IOException {
        File dir = Environment.getExternalStoragePublicDirectory(Environment.DIRECTORY_DOWNLOADS);
        if (dir == null) throw new IOException("找不到系统下载目录");
        if (!dir.exists() && !dir.mkdirs()) throw new IOException("无法创建下载目录");
        File file = new File(dir, safeName(filename));
        FileOutputStream out = null;
        try {
            out = new FileOutputStream(file);
            // 前端传来的就是带 BOM 的 CSV 文本，按原样以 UTF-8 写盘
            out.write(csvText.getBytes(StandardCharsets.UTF_8));
            out.flush();
        } finally {
            if (out != null) {
                try { out.close(); } catch (IOException ignored) {}
            }
        }
    }

    // 去掉文件名里的路径部分，防止前端传来的名字带目录穿越
    private static String safeName(String filename) {
        String name = new File(filename).getName();
        if (name == null || name.isEmpty()) name = "export.csv";
        return name;
    }

    // 异常原因转 plain 中文单行文本（不带换行，避免回调字符串断裂）
    private static String plainReason(Exception e) {
        String m = e.getMessage();
        if (m == null || m.isEmpty()) m = e.getClass().getSimpleName();
        return m.replace('\n', ' ').replace('\r', ' ');
    }

    // 回调前端 window.__yuanqiExportResult(status, message)，status 为 'ok' | 'denied' | 'error'
    private void report(final String status, final String message) {
        if (webView == null) return;
        final String js = "window.__yuanqiExportResult(" + jsString(status) + "," + jsString(message) + ")";
        webView.post(new Runnable() {
            @Override
            public void run() {
                try {
                    webView.evaluateJavascript(js, null);
                } catch (Exception ignored) {
                }
            }
        });
    }

    // 把 Java 字符串转成单引号 JS 字符串字面量：转义反斜杠、引号、换行、
    // 控制字符、U+2028/U+2029，防止回调 JS 被注入或断裂
    static String jsString(String s) {
        if (s == null) return "''";
        StringBuilder b = new StringBuilder(s.length() + 2);
        b.append('\'');
        for (int i = 0; i < s.length(); i++) {
            char c = s.charAt(i);
            switch (c) {
                case '\\': b.append("\\\\"); break;
                case '\'': b.append("\\'"); break;
                case '\n': b.append("\\n"); break;
                case '\r': b.append("\\r"); break;
                case '\t': b.append("\\t"); break;
                case '\b': b.append("\\b"); break;
                case '\f': b.append("\\f"); break;
                case '<': b.append("\\u003c"); break;
                case '>': b.append("\\u003e"); break;
                case '&': b.append("\\u0026"); break;
                case '\u2028': b.append("\\u2028"); break;
                case '\u2029': b.append("\\u2029"); break;
                default:
                    if (c < 0x20) {
                        b.append(String.format("\\u%04x", (int) c));
                    } else {
                        b.append(c);
                    }
            }
        }
        b.append('\'');
        return b.toString();
    }
}
