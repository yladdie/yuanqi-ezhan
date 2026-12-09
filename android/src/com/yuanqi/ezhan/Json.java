// 最小 JSON 解析/序列化（无第三方依赖，与 Node JSON.parse / JSON.stringify
// 在本项目用到的取值范围内保持一致：
//  - 解析后对象保持插入顺序（LinkedHashMap），数组保持顺序；
//  - 数字按 JS Number 的语义输出：整数去尾零，小数用最短表示，
//    科学计数法写成 JS 风格（1e+21 而非 1.0E21）。
package com.yuanqi.ezhan;

import java.util.ArrayList;
import java.util.LinkedHashMap;
import java.util.List;
import java.util.Map;

public final class Json {
    private Json() {}

    /** JSON 数字：保存原始文本，输出时按 JS Number 语义归一化。 */
    public static final class Num {
        public final String raw;
        public Num(String raw) { this.raw = raw; }

        /** 等价于 JS 的 String(Number(raw))。 */
        public String jsString() {
            return normalize(raw);
        }

        /** 等价于 JS JSON.stringify(Number(raw))。 */
        public String toJson() {
            return normalize(raw);
        }

        static String normalize(String raw) {
            if (raw.indexOf('.') < 0 && raw.indexOf('e') < 0 && raw.indexOf('E') < 0) {
                return raw; // 纯整数：原样
            }
            double d;
            try {
                d = Double.parseDouble(raw);
            } catch (NumberFormatException e) {
                return raw;
            }
            if (Double.isNaN(d) || Double.isInfinite(d)) return raw;
            String s = Double.toString(d); // 如 1.5 / 1.0E21 / 1.5E-7
            if (s.endsWith(".0")) s = s.substring(0, s.length() - 2);
            int ePos = s.indexOf('E');
            if (ePos >= 0) {
                String mant = s.substring(0, ePos);
                if (mant.endsWith(".0")) mant = mant.substring(0, mant.length() - 2);
                String exp = s.substring(ePos + 1); // 如 21 / -7
                int expVal = Integer.parseInt(exp);
                s = mant + "e" + (expVal >= 0 ? "+" : "") + expVal;
            }
            return s;
        }
    }

    public static Object parse(String text) {
        Parser p = new Parser(text);
        Object v = p.value();
        p.skipWs();
        if (p.pos != p.text.length()) throw new IllegalArgumentException("JSON trailing data");
        return v;
    }

    public static String stringify(Object value) {
        StringBuilder sb = new StringBuilder();
        write(value, sb);
        return sb.toString();
    }

    public static void write(Object value, StringBuilder sb) {
        if (value == null) {
            sb.append("null");
        } else if (value instanceof String) {
            writeString((String) value, sb);
        } else if (value instanceof Num) {
            sb.append(((Num) value).toJson());
        } else if (value instanceof Number) {
            // Java 侧的 int/long 等：按十进制整数原样输出
            sb.append(value.toString());
        } else if (value instanceof Boolean) {
            sb.append(value.toString());
        } else if (value instanceof Map) {
            sb.append('{');
            boolean first = true;
            for (Map.Entry<?, ?> e : ((Map<?, ?>) value).entrySet()) {
                if (!first) sb.append(',');
                first = false;
                writeString(String.valueOf(e.getKey()), sb);
                sb.append(':');
                write(e.getValue(), sb);
            }
            sb.append('}');
        } else if (value instanceof List) {
            sb.append('[');
            boolean first = true;
            for (Object item : (List<?>) value) {
                if (!first) sb.append(',');
                first = false;
                write(item, sb);
            }
            sb.append(']');
        } else {
            throw new IllegalArgumentException("unsupported JSON value: " + value.getClass());
        }
    }

    public static void writeString(String s, StringBuilder sb) {
        sb.append('"');
        for (int i = 0; i < s.length(); i++) {
            char c = s.charAt(i);
            switch (c) {
                case '"': sb.append("\\\""); break;
                case '\\': sb.append("\\\\"); break;
                case '\b': sb.append("\\b"); break;
                case '\f': sb.append("\\f"); break;
                case '\n': sb.append("\\n"); break;
                case '\r': sb.append("\\r"); break;
                case '\t': sb.append("\\t"); break;
                default:
                    if (c < 0x20) {
                        sb.append(String.format("\\u%04x", (int) c));
                    } else {
                        sb.append(c);
                    }
            }
        }
        sb.append('"');
    }

    private static final class Parser {
        final String text;
        int pos;

        Parser(String text) { this.text = text; }

        void skipWs() {
            while (pos < text.length()) {
                char c = text.charAt(pos);
                if (c == ' ' || c == '\t' || c == '\n' || c == '\r') pos++;
                else break;
            }
        }

        Object value() {
            skipWs();
            if (pos >= text.length()) throw new IllegalArgumentException("unexpected end of JSON");
            char c = text.charAt(pos);
            if (c == '{') return object();
            if (c == '[') return array();
            if (c == '"') return string();
            if (c == 't') { expect("true"); return Boolean.TRUE; }
            if (c == 'f') { expect("false"); return Boolean.FALSE; }
            if (c == 'n') { expect("null"); return null; }
            return number();
        }

        void expect(String lit) {
            if (!text.startsWith(lit, pos)) throw new IllegalArgumentException("bad JSON literal at " + pos);
            pos += lit.length();
        }

        Map<String, Object> object() {
            Map<String, Object> map = new LinkedHashMap<String, Object>();
            pos++; // {
            skipWs();
            if (pos < text.length() && text.charAt(pos) == '}') { pos++; return map; }
            while (true) {
                skipWs();
                String key = string();
                skipWs();
                if (pos >= text.length() || text.charAt(pos) != ':')
                    throw new IllegalArgumentException("expected ':' at " + pos);
                pos++;
                map.put(key, value());
                skipWs();
                if (pos >= text.length()) throw new IllegalArgumentException("unterminated object");
                char c = text.charAt(pos++);
                if (c == '}') return map;
                if (c != ',') throw new IllegalArgumentException("expected ',' in object at " + pos);
            }
        }

        List<Object> array() {
            List<Object> list = new ArrayList<Object>();
            pos++; // [
            skipWs();
            if (pos < text.length() && text.charAt(pos) == ']') { pos++; return list; }
            while (true) {
                list.add(value());
                skipWs();
                if (pos >= text.length()) throw new IllegalArgumentException("unterminated array");
                char c = text.charAt(pos++);
                if (c == ']') return list;
                if (c != ',') throw new IllegalArgumentException("expected ',' in array at " + pos);
            }
        }

        String string() {
            if (text.charAt(pos) != '"') throw new IllegalArgumentException("expected string at " + pos);
            pos++;
            StringBuilder sb = new StringBuilder();
            while (pos < text.length()) {
                char c = text.charAt(pos++);
                if (c == '"') return sb.toString();
                if (c == '\\') {
                    if (pos >= text.length()) break;
                    char e = text.charAt(pos++);
                    switch (e) {
                        case '"': sb.append('"'); break;
                        case '\\': sb.append('\\'); break;
                        case '/': sb.append('/'); break;
                        case 'b': sb.append('\b'); break;
                        case 'f': sb.append('\f'); break;
                        case 'n': sb.append('\n'); break;
                        case 'r': sb.append('\r'); break;
                        case 't': sb.append('\t'); break;
                        case 'u':
                            if (pos + 4 > text.length())
                                throw new IllegalArgumentException("bad \\u escape");
                            sb.append((char) Integer.parseInt(text.substring(pos, pos + 4), 16));
                            pos += 4;
                            break;
                        default: throw new IllegalArgumentException("bad escape \\" + e);
                    }
                } else {
                    sb.append(c);
                }
            }
            throw new IllegalArgumentException("unterminated string");
        }

        Num number() {
            int start = pos;
            if (pos < text.length() && text.charAt(pos) == '-') pos++;
            while (pos < text.length() && Character.isDigit(text.charAt(pos))) pos++;
            if (pos < text.length() && text.charAt(pos) == '.') {
                pos++;
                while (pos < text.length() && Character.isDigit(text.charAt(pos))) pos++;
            }
            if (pos < text.length() && (text.charAt(pos) == 'e' || text.charAt(pos) == 'E')) {
                pos++;
                if (pos < text.length() && (text.charAt(pos) == '+' || text.charAt(pos) == '-')) pos++;
                while (pos < text.length() && Character.isDigit(text.charAt(pos))) pos++;
            }
            if (pos == start) throw new IllegalArgumentException("bad number at " + start);
            return new Num(text.substring(start, pos));
        }
    }
}
