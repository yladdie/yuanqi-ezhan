#!/bin/bash
# 交院元气e站 Android 版手工打包：aapt2 + javac + d8 + zipalign + apksigner
# （无 Gradle，不联网；构建流程与内部构建脚本一致）
#
# 环境要求
#   - JDK 17（javac、keytool 在 PATH 里，或设置 JAVA_HOME）
#   - Android SDK：设置环境变量 ANDROID_HOME，SDK 内须有
#       platforms/android-34/android.jar
#       build-tools/34.0.0（aapt2、d8、zipalign、apksigner）
#   - Python 3（把 classes.dex 装进 apk 的小步骤用）
#
# 用法
#   1. 填配置：Signer.java 的 SIGN_SALT、Gateway.java 的
#      GATEWAY_BASE / APP_ID / ORG_CODE（见 README.md「填写配置」）。
#   2. 打包：
#        bash build.sh
#      脚本会先把 ../assets/frontend/ 同步进 assets/（只删 assets 内容，
#      不动源码），再编译打包。首次运行会生成 debug keystore
#      （见「签名」一节），产物在 out/ 交院元气e站.apk。
#
# 签名（自备 / 自生成 debug keystore）
#   - 本仓库不提供任何 keystore，也不提供任何口令文件。
#     keystore 默认是当前目录下的 debug.keystore；已有则复用
#     （保证升级签名一致），没有则用 keytool 生成一个新的。
#   - 口令来源（按优先级）：环境变量 KEYSTORE_PASS；未设置时交互式
#     提示输入（终端不回显）。密钥口令默认与 keystore 口令相同，
#     可用环境变量 KEY_PASS 单独指定；别名默认 yuanqi，
#     可用环境变量 KEY_ALIAS 修改。
#   - debug.keystore 和口令绝不能进仓库：它们只属于构建者本人。
#     提交前请确认 .gitignore 里有 *.keystore（顶层 .gitignore
#     已包含）；口令不要写进任何文件、不要发给别人。
#   - 换电脑/丢 keystore 后无法再用同一签名升级已安装的旧版，只能
#     卸载重装；请自行备份好 keystore 和口令。
set -e
export LC_ALL=C.UTF-8 LANG=C.UTF-8

# ---- 环境检查（只用环境变量，不写死任何本地绝对路径）----
if [ -z "$ANDROID_HOME" ]; then
  echo "错误：未设置 ANDROID_HOME（应指向 Android SDK 根目录）" >&2
  exit 1
fi
ANDROID_JAR="$ANDROID_HOME/platforms/android-34/android.jar"
BT="$ANDROID_HOME/build-tools/34.0.0"
for f in "$ANDROID_JAR" "$BT/aapt2" "$BT/d8" "$BT/zipalign" "$BT/apksigner"; do
  if [ ! -e "$f" ]; then
    echo "错误：找不到 $f，请确认 SDK 已安装 platform 34 与 build-tools 34.0.0" >&2
    exit 1
  fi
done
if ! command -v javac >/dev/null 2>&1; then
  echo "错误：找不到 javac，请安装 JDK 17 并把它放进 PATH（或设置 JAVA_HOME）" >&2
  exit 1
fi
if ! command -v keytool >/dev/null 2>&1; then
  echo "错误：找不到 keytool（随 JDK 提供），请安装 JDK 17" >&2
  exit 1
fi

APK_NAME="交院元气e站.apk"
OUT_DIR="${OUT_DIR:-out}"
BUILD_DIR="${BUILD_DIR:-build}"
KEYSTORE_PATH="${KEYSTORE_PATH:-debug.keystore}"
KEY_ALIAS="${KEY_ALIAS:-yuanqi}"

cd "$(dirname "$0")"

# ---- 0. 同步前端进 assets（与 ../assets/frontend 逐字节一致）----
if [ ! -d ../assets/frontend ] || [ ! -f ../assets/frontend/index.html ]; then
  echo "错误：找不到前端产物 ../assets/frontend/index.html（见 README.md「准备前端产物」）" >&2
  exit 1
fi
rm -rf assets
mkdir -p assets
cp -r ../assets/frontend/. assets/
ls -l assets assets/assets

if grep -q "YOUR_SIGN_SALT" src/com/yuanqi/ezhan/Signer.java \
   || grep -q "YOUR_GATEWAY_HOST\|YOUR_APP_ID\|YOUR_ORG_CODE" src/com/yuanqi/ezhan/Gateway.java; then
  echo "警告：Signer.java / Gateway.java 里仍有 YOUR_xxx 占位符未填真实值，" >&2
  echo "打出的包无法签名请求、无法连网关。确认要继续请按回车，取消请按 Ctrl-C。" >&2
  read -r _
fi
mkdir -p "$BUILD_DIR" "$OUT_DIR"

# ---- 1. keystore（已有则复用，没有则生成；口令不落盘）----
if [ ! -f "$KEYSTORE_PATH" ]; then
  if [ -z "$KEYSTORE_PASS" ]; then
    echo "首次构建：生成 debug keystore $KEYSTORE_PATH"
    echo -n "请设置 keystore 口令（输入不回显，务必记好）："
    read -rs KEYSTORE_PASS
    echo
    if [ -z "$KEYSTORE_PASS" ]; then
      echo "错误：口令为空" >&2
      exit 1
    fi
  fi
  KEY_PASS="${KEY_PASS:-$KEYSTORE_PASS}"
  keytool -genkeypair -keystore "$KEYSTORE_PATH" -alias "$KEY_ALIAS" \
    -keyalg RSA -keysize 2048 -validity 10000 \
    -dname "CN=Yuanqi Ezhan, O=Yuanqi, C=CN" \
    -storepass "$KEYSTORE_PASS" -keypass "$KEY_PASS" -noprompt
  echo "keystore 已生成：$KEYSTORE_PATH（别名 $KEY_ALIAS）。请备份它和口令，绝不要提交进仓库。"
elif [ -z "$KEYSTORE_PASS" ]; then
  echo -n "请输入 $KEYSTORE_PATH 的口令（输入不回显）："
  read -rs KEYSTORE_PASS
  echo
fi
KEY_PASS="${KEY_PASS:-$KEYSTORE_PASS}"
export KEYSTORE_PASS KEY_PASS

# ---- 2. 编译资源 + 链接（assets 随 -A 打进 apk）----
"$BT/aapt2" compile --dir res -o "$BUILD_DIR/compiled.zip"
"$BT/aapt2" link -I "$ANDROID_JAR" --manifest AndroidManifest.xml \
  -A assets -o "$BUILD_DIR/app-unsigned.apk" "$BUILD_DIR/compiled.zip"

# ---- 3. 编译 Java（API 8 字节码，bootclasspath 用 android.jar）----
rm -rf "$BUILD_DIR/classes" "$BUILD_DIR/dex-out"
mkdir -p "$BUILD_DIR/classes" "$BUILD_DIR/dex-out"
javac -g:none -encoding UTF-8 -source 8 -target 8 \
  -bootclasspath "$ANDROID_JAR" -cp "$ANDROID_JAR" \
  -d "$BUILD_DIR/classes" src/com/yuanqi/ezhan/*.java

# ---- 4. dex ----
"$BT/d8" --lib "$ANDROID_JAR" --release --output "$BUILD_DIR/dex-out" \
  "$BUILD_DIR"/classes/com/yuanqi/ezhan/*.class

# ---- 5. 把 classes.dex 加进 apk（放根目录）----
python3 - "$PWD/$BUILD_DIR/app-unsigned.apk" "$PWD/$BUILD_DIR/dex-out/classes.dex" <<'PYEOF'
import sys, zipfile
apk, dex = sys.argv[1], sys.argv[2]
with zipfile.ZipFile(apk, "a", zipfile.ZIP_DEFLATED) as z:
    z.write(dex, "classes.dex")
print("added classes.dex")
PYEOF

# ---- 6. 对齐 + 签名 ----
"$BT/zipalign" -f 4 "$BUILD_DIR/app-unsigned.apk" "$BUILD_DIR/app-aligned.apk"
"$BT/apksigner" sign --ks "$KEYSTORE_PATH" --ks-alias "$KEY_ALIAS" \
  --ks-pass env:KEYSTORE_PASS --key-pass env:KEY_PASS \
  --out "$OUT_DIR/$APK_NAME" "$BUILD_DIR/app-aligned.apk"

echo "=== built: $OUT_DIR/$APK_NAME ==="
ls -l "$OUT_DIR/$APK_NAME"
"$BT/aapt2" dump badging "$OUT_DIR/$APK_NAME"
"$BT/apksigner" verify --verbose "$OUT_DIR/$APK_NAME"
