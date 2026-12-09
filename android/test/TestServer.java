// Linux 静态服务测试：用目录版 AssetLoader 跑 LocalServer，供 curl 验证。
package com.yuanqi.ezhan;

import java.io.File;
import java.io.IOException;
import java.nio.file.Files;

public class TestServer {
    public static void main(String[] args) throws Exception {
        final File root = new File(args[0]);
        LocalServer server = new LocalServer(new LocalServer.AssetLoader() {
            @Override
            public byte[] load(String path) throws IOException {
                File f = new File(root, path);
                if (!f.isFile()) return null;
                return Files.readAllBytes(f.toPath());
            }
        });
        int port = server.start();
        System.out.println("LISTENING " + port);
        // 保持运行，直到进程被杀
        Object lock = new Object();
        synchronized (lock) { lock.wait(); }
    }
}
