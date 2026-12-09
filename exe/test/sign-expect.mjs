// 生成 Node 版期望签名/请求，供 Go 对照测试（server_test.go）读取。
//
// 盐的来源：环境变量 SIGN_SALT；不设时用占位值 YOUR_SIGN_SALT。
// 用占位盐生成的 sign-expect.json 只与同样填了占位值的 secrets.go 配对，
// 只能验证“Go 版和 Node 版签名逻辑是否一致”，不能验证真实盐。
// 填了真实 secrets.go 之后，用真实盐重新生成再跑测试：
//   SIGN_SALT=<真实盐> node test/sign-expect.mjs
// 注意：不要把含真实盐算出的 sign-expect.json 提交进仓库。
import { writeFileSync } from "node:fs";
import { createHash } from "node:crypto";

const SALT = process.env.SIGN_SALT || "YOUR_SIGN_SALT";
const TS = "1700000000000";
const NONCE = "0.123456789";

function md5Hex(t) {
  return createHash("md5").update(t, "utf8").digest("hex");
}
function pickScalars(p) {
  const out = {};
  for (const [k, v] of Object.entries(p || {})) {
    if (typeof v === "string" || typeof v === "number" || typeof v === "boolean") out[k] = v;
  }
  return out;
}
function signParams(params) {
  let raw = "";
  for (const k of Object.keys(params).sort()) raw += k + String(params[k]);
  return md5Hex(raw + SALT);
}

const payload = { memberId: "2023001234", orgId: "YOUR_ORG_CODE", pageNum: 1, flag: true, nested: { x: 1 }, arr: [1, 2] };
const sign = signParams({ ...pickScalars(payload), ts: TS, nonce: NONCE });

// 期望文件结构：按风格 -> {sign, query?, body}
const expect = {
  body: { sign, body: { ...payload, sign, ts: TS, nonce: NONCE } },
  params: {
    sign,
    query: { ...pickScalars(payload), sign, ts: TS, nonce: NONCE },
    body: { sign, ts: TS, nonce: NONCE },
  },
  plain: { sign, body: { ...payload } },
};
writeFileSync(new URL("./sign-expect.json", import.meta.url), JSON.stringify(expect, null, 2));
console.log("sign =", sign);
console.log("期望文件已生成");
