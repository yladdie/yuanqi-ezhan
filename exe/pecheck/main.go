// pe资源检查：列出 exe 的 .rsrc，校验图标组（6档）、版本信息与 manifest。
package main

import (
	"bytes"
	"debug/pe"
	"encoding/binary"
	"fmt"
	"os"
	"sort"
	"strings"
)

func main() {
	if len(os.Args) < 2 {
		fmt.Println("用法: pecheck <exe>")
		os.Exit(2)
	}
	f, err := pe.Open(os.Args[1])
	if err != nil {
		fmt.Println("打开失败:", err)
		os.Exit(1)
	}
	defer f.Close()
	fmt.Println("机器类型:", f.Machine, "| 段数:", len(f.Sections), "| 特征:", f.Characteristics)
	for _, s := range f.Sections {
		fmt.Printf("段 %-8s 大小 %d\n", s.Name, s.Size)
	}
	// 通过符号表外的方式读 .rsrc：用 pe.File.Section(".rsrc") 再手动解析资源目录。
	rsrc := f.Section(".rsrc")
	if rsrc == nil {
		fmt.Println("FAIL: 没有 .rsrc 资源段")
		os.Exit(1)
	}
	data, err := rsrc.Data()
	if err != nil {
		fmt.Println("读 .rsrc 失败:", err)
		os.Exit(1)
	}
	// 资源数据项里的 OffsetToData 是 RVA，需换算成 .rsrc 段内偏移。
	rsrcVA := rsrc.VirtualAddress
	fmt.Println(".rsrc 大小:", len(data))
	type entry struct {
		typ  uint32
		id   uint32
		lang uint32
		off  uint32
		size uint32
	}
	var entries []entry
	var walk func(off uint32, level int, typ, id uint32)
	walk = func(off uint32, level int, typ, id uint32) {
		if int(off)+16 > len(data) {
			return
		}
		named := binary.LittleEndian.Uint16(data[off+12:])
		ids := binary.LittleEndian.Uint16(data[off+14:])
		for i := 0; i < int(named)+int(ids); i++ {
			e := off + 16 + uint32(i)*8
			name := binary.LittleEndian.Uint32(data[e:])
			target := binary.LittleEndian.Uint32(data[e+4:])
			isDir := target&0x80000000 != 0
			target &= 0x7fffffff
			if level == 0 {
				if isDir {
					walk(target, 1, name, 0)
				}
			} else if level == 1 {
				if isDir {
					walk(target, 2, typ, name)
				}
			} else {
				if !isDir {
					doff := binary.LittleEndian.Uint32(data[target:])
					dsize := binary.LittleEndian.Uint32(data[target+4:])
					entries = append(entries, entry{typ, id, name, doff - rsrcVA, dsize})
				}
			}
		}
	}
	walk(0, 0, 0, 0)
	sort.Slice(entries, func(i, j int) bool {
		if entries[i].typ != entries[j].typ {
			return entries[i].typ < entries[j].typ
		}
		return entries[i].id < entries[j].id
	})
	names := map[uint32]string{3: "RT_ICON", 14: "RT_GROUP_ICON", 16: "RT_VERSION", 24: "RT_MANIFEST"}
	for _, e := range entries {
		n, ok := names[e.typ]
		if !ok {
			n = fmt.Sprintf("TYPE_%d", e.typ)
		}
		fmt.Printf("资源 %s id=%d lang=%d 偏移=%d 大小=%d\n", n, e.id, e.lang, e.off, e.size)
	}
	// 校验图标组：解析 GRPICONDIR，逐项核对尺寸与数据完整性（PNG 魔数）。
	iconOK := true
	iconCount := 0
	for _, e := range entries {
		if e.typ != 14 {
			continue
		}
		raw := data[e.off : e.off+e.size]
		if len(raw) < 6 {
			iconOK = false
			continue
		}
		count := int(binary.LittleEndian.Uint16(raw[4:]))
		iconCount = count
		fmt.Printf("图标组: %d 档\n", count)
		for i := 0; i < count; i++ {
			o := 6 + i*14
			w := int(raw[o])
			if w == 0 {
				w = 256
			}
			h := int(raw[o+1])
			if h == 0 {
				h = 256
			}
			sz := binary.LittleEndian.Uint32(raw[o+8:])
			rid := binary.LittleEndian.Uint16(raw[o+12:])
			// 找对应 RT_ICON 数据
			found := false
			for _, ie := range entries {
				if ie.typ == 3 && ie.id == uint32(rid) {
					found = true
					if ie.size != sz {
						fmt.Printf("  FAIL: %dx%d 图标 id=%d 大小不一致（组 %d / 实际 %d）\n", w, h, rid, sz, ie.size)
						iconOK = false
					}
					png := data[ie.off : ie.off+ie.size]
					if len(png) < 4 || !bytes.Equal(png[:4], []byte{0x89, 'P', 'N', 'G'}) {
						fmt.Printf("  FAIL: %dx%d 图标 id=%d 不是 PNG 数据\n", w, h, rid)
						iconOK = false
					} else {
						fmt.Printf("  图标 %dx%d id=%d %d 字节 PNG 完整\n", w, h, rid, sz)
					}
				}
			}
			if !found {
				fmt.Printf("  FAIL: %dx%d 图标 id=%d 找不到 RT_ICON 数据\n", w, h, rid)
				iconOK = false
			}
		}
	}
	if iconCount != 6 || !iconOK {
		fmt.Println("FAIL: 图标校验未通过")
		os.Exit(1)
	}
	// 版本信息里找中文名。
	verOK := false
	for _, e := range entries {
		if e.typ == 16 {
			raw := data[e.off : e.off+e.size]
			utf16name, _ := encodeUTF16("交院元气e站")
			if bytes.Contains(raw, utf16name) {
				verOK = true
				fmt.Println("版本信息含“交院元气e站”")
			}
		}
	}
	// manifest 检查
	manOK := false
	for _, e := range entries {
		if e.typ == 24 {
			raw := string(data[e.off : e.off+e.size])
			if strings.Contains(strings.ToLower(raw), "permonitorv2") {
				manOK = true
				fmt.Println("manifest 含 PerMonitorV2 DPI 设置")
			}
		}
	}
	fmt.Printf("图标6档: %v | 版本信息: %v | manifest: %v\n", iconOK, verOK, manOK)
	if !verOK || !manOK {
		os.Exit(1)
	}
	fmt.Println("资源校验全部通过")
}

func encodeUTF16(s string) ([]byte, error) {
	var buf bytes.Buffer
	for _, r := range s {
		if err := binary.Write(&buf, binary.LittleEndian, uint16(r)); err != nil {
			return nil, err
		}
	}
	return buf.Bytes(), nil
}
