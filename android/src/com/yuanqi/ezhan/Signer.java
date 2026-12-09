// 签名逻辑：与 exe/server.go 逐行对应。
//   signParams: 取标量字段按 key 排序拼 key+value，再拼盐，MD5 小写 hex。
//   freshSignFields: ts = 毫秒时间戳字符串，nonce = Math.random() 字符串，
//   sign = signParams({...payload 标量, ts, nonce})。
//
// 关于签名盐 SIGN_SALT（使用前必读）：
//   盐是服务端用来校验请求签名的共享密钥原文，来自官方元气e站小程序的
//   逆向分析（小程序包内嵌的签名逻辑），不是本项目自己生成的随机值。
//   填入方法：把官方小程序/官方客户端里实际使用的盐字符串原样填进
//   下面的 SIGN_SALT 常量（不要改签名算法，算法本身与服务端一致）。
//   公开风险：盐一旦公开，任何人都能按同一算法伪造合法签名去请求
//   元气e站网关；服务方一旦发现盐泄露，可能会轮换盐（那时本应用的
//   签名会全部失效，需要重新提取新盐），也可能封禁异常调用的账号。
//   因此这个公开仓库里只留占位符，真实盐只应出现在你自己本地构建
//   的版本里，绝不要把填了真实盐的源码再提交回公开仓库。
package com.yuanqi.ezhan;

import java.nio.charset.StandardCharsets;
import java.security.MessageDigest;
import java.security.NoSuchAlgorithmException;
import java.util.ArrayList;
import java.util.Collections;
import java.util.LinkedHashMap;
import java.util.List;
import java.util.Map;

public final class Signer {
    private Signer() {}

    // 签名盐：填入从官方客户端得到的真实盐字符串（见文件头说明）。
    // 公开仓库里只能是占位符；构建发布版之前在本地替换成本文。
    private static final String SIGN_SALT = "YOUR_SIGN_SALT";

    public static String md5Hex(String text) {
        try {
            MessageDigest md = MessageDigest.getInstance("MD5");
            byte[] digest = md.digest(text.getBytes(StandardCharsets.UTF_8));
            StringBuilder sb = new StringBuilder(32);
            for (byte b : digest) {
                sb.append(Character.forDigit((b >> 4) & 0xF, 16));
                sb.append(Character.forDigit(b & 0xF, 16));
            }
            return sb.toString();
        } catch (NoSuchAlgorithmException e) {
            throw new IllegalStateException("MD5 unavailable", e);
        }
    }

    static String salt() {
        return SIGN_SALT;
    }

    /** 等价于 JS 的 String(value)：只处理标量。 */
    static String scalarToString(Object value) {
        if (value instanceof String) return (String) value;
        if (value instanceof Json.Num) return ((Json.Num) value).jsString();
        if (value instanceof Boolean) return value.toString();
        throw new IllegalArgumentException("not a scalar: " + value);
    }

    /** 等价于 server.go 的 pickScalars：只保留 string / number / boolean。 */
    public static Map<String, Object> pickScalars(Map<String, Object> payload) {
        Map<String, Object> out = new LinkedHashMap<String, Object>();
        if (payload == null) return out;
        for (Map.Entry<String, Object> e : payload.entrySet()) {
            Object v = e.getValue();
            if (v instanceof String || v instanceof Json.Num || v instanceof Boolean) {
                out.put(e.getKey(), v);
            }
        }
        return out;
    }

    /** 等价于 server.go 的 signParams。 */
    public static String signParams(Map<String, Object> params) {
        List<String> keys = new ArrayList<String>(params.keySet());
        Collections.sort(keys); // String.compareTo 按 UTF-16 码元比较，与 JS 默认 sort 一致
        StringBuilder raw = new StringBuilder();
        for (String key : keys) {
            raw.append(key).append(scalarToString(params.get(key)));
        }
        return md5Hex(raw.toString() + salt());
    }

    /**
     * 等价于 server.go 里 gateway() 现算 sign/ts/nonce 的逻辑。
     * fixedTs / fixedNonce 为 null 时现取（生产路径）；测试时可传入固定值。
     */
    public static Map<String, String> freshSignFields(Map<String, Object> payload,
                                                       String fixedTs, String fixedNonce) {
        String ts = fixedTs != null ? fixedTs : String.valueOf(System.currentTimeMillis());
        String nonce = fixedNonce != null ? fixedNonce : String.valueOf(Math.random());
        Map<String, Object> params = pickScalars(payload);
        params.put("ts", ts);
        params.put("nonce", nonce);
        String sign = signParams(params);
        Map<String, String> out = new LinkedHashMap<String, String>();
        out.put("sign", sign);
        out.put("ts", ts);
        out.put("nonce", nonce);
        return out;
    }

    public static Map<String, String> freshSignFields(Map<String, Object> payload) {
        return freshSignFields(payload, null, null);
    }
}
