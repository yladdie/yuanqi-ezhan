// 签名等效验证：固定 ts / nonce，对 body / params / plain 三种风格
// 分别打印构造出的 URL、body、请求头，与 Node 版逐字节比对。
// 另测 MD5 已知向量（含中文 UTF-8）。
//
// 注意：
//   1. 本文件里的 orgCode / orgId / 学号 / 密码都是测试假值，与
//      Signer.java 的 YOUR_SIGN_SALT、Gateway.java 的 YOUR_xxx 占位
//      常量配套使用。先在 Signer.java / Gateway.java 里填入真实值，
//      再跑本测试，否则算出的 sign 与官方期望值对不上是正常的。
//   2. 原内部版的 Node 对照脚本 test/sign-test.mjs 没有放进公开包，
//      因为它里面以明文写了真实签名盐和真实网关地址/appid/orgCode。
//      需要 Node 对照时，可按本文件的请求结构自行重建一个对照脚本，
//      盐和地址填你自己的真实值，且不要提交进仓库。
package com.yuanqi.ezhan;

import java.util.LinkedHashMap;
import java.util.Map;

public class SignTest {
    static void md5(String input, String expected) {
        String got = Signer.md5Hex(input);
        System.out.println("MD5|" + input + "|" + got + "|" + (got.equals(expected) ? "OK" : "MISMATCH expected=" + expected));
    }

    static void req(String label, String argsJson, String ts, String nonce) {
        @SuppressWarnings("unchecked")
        Map<String, Object> args = (Map<String, Object>) Json.parse(argsJson);
        Gateway.Request r = Gateway.buildRequest(args, ts, nonce);
        System.out.println("REQ|" + label + "|" + r.url + "|" + r.bodyJson + "|" + Json.stringify(r.headers));
    }

    public static void main(String[] args) {
        md5("", "d41d8cd98f00b204e9800998ecf8427e");
        md5("abc", "900150983cd24fb0d6963f7d28e17f72");
        md5("The quick brown fox jumps over the lazy dog", "9e107d9d372bb6826bd81d3542a419d6");
        md5("元气e站", "08c2c578d7a47684b2eb7c70d982da10"); // 与 Node 端一致，另用 md5sum 复核

        String ts = "1700000000000";
        String nonce = "0.1234567890123456";
        String payload = "{\"orgCode\":\"YOUR_ORG_CODE\",\"interfaceType\":4,\"loginType\":1,\"openId\":\"\","
                + "\"channelType\":3,\"schoolRollId\":\"20230001\",\"password\":\"test123\","
                + "\"flag\":true,\"nested\":{\"a\":1},\"tags\":[\"x\",\"y\"],\"score\":1.5,\"big\":100,"
                + "\"note\":\"取水码 测试\"}";
        req("body", "{\"path\":\"/app/app/login\",\"style\":\"body\",\"payload\":" + payload + ",\"token\":\"tok-abc-123\"}", ts, nonce);
        req("params", "{\"path\":\"/app/api/order/page\",\"style\":\"params\",\"payload\":" + payload + "}", ts, nonce);
        req("plain", "{\"path\":\"/app/api/org/getOrgLoginConfig\",\"style\":\"plain\",\"payload\":{\"orgId\":\"YOUR_ORG_ID\"}}", ts, nonce);
        req("body-notoken", "{\"path\":\"/app/app/login\",\"style\":\"body\",\"payload\":{\"a\":1}}", ts, nonce);
        req("dsoporder", "{\"path\":\"/dsoporder/api/recharge/cashierQueryOrder\",\"style\":\"body\",\"payload\":{\"orderNo\":\"DS202612090001\",\"channelCode\":\"ykt\"}}", ts, nonce);

        // 校验路径 / 风格应抛错
        try {
            Gateway.buildRequest((Map<String, Object>) Json.parse(
                    "{\"path\":\"/evil/path\",\"style\":\"body\",\"payload\":{}}"), ts, nonce);
            System.out.println("VALID|bad-path|NO-ERROR-MISMATCH");
        } catch (IllegalArgumentException e) {
            System.out.println("VALID|bad-path|" + e.getMessage());
        }
        try {
            Gateway.buildRequest((Map<String, Object>) Json.parse(
                    "{\"path\":\"/app/x\",\"style\":\"weird\",\"payload\":{}}"), ts, nonce);
            System.out.println("VALID|bad-style|NO-ERROR-MISMATCH");
        } catch (IllegalArgumentException e) {
            System.out.println("VALID|bad-style|" + e.getMessage());
        }
    }
}
