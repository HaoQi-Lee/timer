// Command peinfo 打印可执行文件的 PE 子系统和嵌入的资源，用来确认双击时不会
// 弹控制台窗口、图标 / DPI 清单 / 版本信息都链进去了。
//
// 用法：go run ./tools/peinfo [-icon out.png] timer.exe
//
// -icon 把 exe 里最大的那张图标导出成 PNG，不用去资源管理器里眯眼看。
package main

import (
	"bytes"
	"encoding/binary"
	"flag"
	"fmt"
	"image"
	"image/png"
	"os"
	"strconv"
	"strings"
	"unicode/utf16"

	"debug/pe"
	"github.com/tc-hib/winres"
)

func main() {
	iconOut := flag.String("icon", "", "把 exe 里最大的那张图标导出到这个 PNG 路径")
	flag.Parse()
	if flag.NArg() < 1 {
		fmt.Fprintln(os.Stderr, "用法: peinfo [-icon out.png] <可执行文件>")
		os.Exit(1)
	}
	path := flag.Arg(0)
	f, err := pe.Open(path)
	if err != nil {
		fmt.Fprintln(os.Stderr, "打不开:", err)
		os.Exit(1)
	}
	defer f.Close()

	const (
		subsystemGUI     = 2
		subsystemConsole = 3
	)

	var subsystem uint16
	switch oh := f.OptionalHeader.(type) {
	case *pe.OptionalHeader32:
		subsystem = oh.Subsystem
	case *pe.OptionalHeader64:
		subsystem = oh.Subsystem
	}

	switch subsystem {
	case subsystemGUI:
		fmt.Println("子系统: Windows GUI —— 双击不会弹控制台窗口")
	case subsystemConsole:
		fmt.Println("子系统: Windows Console —— 双击会弹一个黑色控制台窗口")
	default:
		fmt.Printf("子系统: %d\n", subsystem)
	}

	printResources(path, *iconOut)
}

// printResources 列出 exe 里嵌入的图标 / 清单 / 版本信息。
//
// 这些都来自 go build 自动链接的 *_windows_<arch>.syso（见 tools/mkicon）；
// 一样都没有就是忘了跑 go run ./tools/mkicon 直接 go build 了。
func printResources(path, iconOut string) {
	exe, err := os.Open(path)
	if err != nil {
		fmt.Fprintln(os.Stderr, "打不开:", err)
		os.Exit(1)
	}
	defer exe.Close()

	rs, err := winres.LoadFromEXE(exe)
	if err != nil || rs == nil || rs.Count() == 0 {
		fmt.Println("资源: 无 —— 图标、DPI 清单、版本信息都没链进去（先跑 go run ./tools/mkicon 再 go build）")
		return
	}

	// 按资源类型扫一遍：图标组（资源管理器显示 ID 最小的那组）、清单、版本信息
	var iconGroup winres.Identifier
	hasManifest := false
	var versionData []byte
	var types []string
	rs.Walk(func(typeID, resID winres.Identifier, _ uint16, data []byte) bool {
		switch typeID {
		case winres.RT_GROUP_ICON:
			if iconGroup == nil || identLess(resID, iconGroup) {
				iconGroup = resID
			}
			types = appendUnique(types, "图标组")
		case winres.RT_MANIFEST:
			hasManifest = true
			types = appendUnique(types, "清单")
		case winres.RT_VERSION:
			if len(data) > len(versionData) {
				versionData = data
			}
			types = appendUnique(types, "版本信息")
		case winres.RT_ICON:
			types = appendUnique(types, "图标")
		}
		return true
	})
	fmt.Printf("资源类型: %s\n", strings.Join(types, "、"))

	if iconGroup != nil {
		if ico, err := rs.GetIcon(iconGroup); err == nil {
			var buf bytes.Buffer
			_ = ico.SaveICO(&buf)
			fmt.Printf("图标: %d 个尺寸（%s px）\n", icoCount(buf.Bytes()), strings.Join(icoSizes(buf.Bytes()), " / "))
			if iconOut != "" {
				if err := exportLargestIcon(buf.Bytes(), iconOut); err != nil {
					fmt.Fprintln(os.Stderr, "导出图标失败:", err)
					os.Exit(1)
				}
				fmt.Println("已导出最大图标到", iconOut)
			}
		}
	} else {
		fmt.Println("图标: 无")
	}
	if hasManifest {
		fmt.Println("清单: 有（DPI 感知等）")
	} else {
		fmt.Println("清单: 无")
	}
	if keys := versionStrings(versionData); len(keys) > 0 {
		for _, k := range []string{"ProductName", "FileDescription", "ProductVersion", "FileVersion"} {
			if v, ok := keys[k]; ok {
				fmt.Printf("版本信息 %s: %s\n", k, v)
			}
		}
	} else {
		fmt.Println("版本信息: 无")
	}
}

// identLess 给资源 ID 排序：数字 ID 在前，同类型按值比。
func identLess(a, b winres.Identifier) bool {
	ai, aOK := a.(winres.ID)
	bi, bOK := b.(winres.ID)
	switch {
	case aOK && bOK:
		return ai < bi
	case aOK:
		return true
	case bOK:
		return false
	default:
		return a.(winres.Name) < b.(winres.Name)
	}
}

func appendUnique(s []string, v string) []string {
	for _, x := range s {
		if x == v {
			return s
		}
	}
	return append(s, v)
}

// exportLargestIcon 把 ICO 里边长最大的那张图导出成 PNG。
// winres 写的条目本身就是 PNG，直接落盘；遇到 BMP（DIB）条目就解码再编码。
func exportLargestIcon(ico []byte, path string) error {
	best, bestSize := -1, -1
	for i, s := range icoSizes(ico) {
		if n, _ := strconv.Atoi(s); n > bestSize {
			best, bestSize = i, n
		}
	}
	if best < 0 {
		return fmt.Errorf("ICO 里没有图片")
	}
	off := 6 + 16*best
	dataOff := int(binary.LittleEndian.Uint32(ico[off+12:]))
	dataLen := int(binary.LittleEndian.Uint32(ico[off+8:]))
	data := ico[dataOff : dataOff+dataLen]

	f, err := os.Create(path)
	if err != nil {
		return err
	}
	defer f.Close()
	if bytes.HasPrefix(data, []byte("\x89PNG")) {
		_, err = f.Write(data)
		return err
	}
	img, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return err
	}
	return png.Encode(f, img)
}

// icoCount 读 ICO 目录里的图片数。
func icoCount(b []byte) int {
	if len(b) < 6 {
		return 0
	}
	return int(binary.LittleEndian.Uint16(b[4:6]))
}

// icoSizes 读 ICO 目录里每张图的边长（0 表示 256）。
func icoSizes(b []byte) []string {
	n := icoCount(b)
	out := make([]string, 0, n)
	for i := 0; i < n && 6+16*i < len(b); i++ {
		w := int(b[6+16*i])
		if w == 0 {
			w = 256
		}
		out = append(out, strconv.Itoa(w))
	}
	return out
}

// versionKeys 是 StringFileInfo 里认识的键。
var versionKeys = []string{"CompanyName", "FileDescription", "FileVersion", "ProductName", "ProductVersion", "LegalCopyright", "Comments"}

// versionStrings 从 RT_VERSION 的二进制里粗略抠出 StringFileInfo 的键值对。
//
// 整段是 UTF-16LE 的 \0 分隔串，但每个 String 结构开头的 3 个 WORD（长度 / 值长 / 类型）
// 紧贴在键名前面，切成片段后长这样："4\x06\x01FileDescription"——所以键名按后缀匹配，
// 前缀最多 3 个非字母字符；键后面跟着的下一个片段就是值（值本身没有头）。
func versionStrings(data []byte) map[string]string {
	tokens := versionStringsTokens(data)
	out := map[string]string{}
	for i := 0; i < len(tokens); i++ {
		k, ok := versionKey(tokens[i])
		if !ok || i+1 >= len(tokens) {
			continue
		}
		// 值为空时下一个片段就是下一个键，不能把它当成值
		if _, next := versionKey(tokens[i+1]); !next {
			out[k] = tokens[i+1]
		}
	}
	return out
}

// versionKey 判断片段是不是某个键名（允许前面挂着结构头的残余）。
func versionKey(tok string) (string, bool) {
	for _, k := range versionKeys {
		if !strings.HasSuffix(tok, k) {
			continue
		}
		pre := []rune(tok[:len(tok)-len(k)])
		if len(pre) > 3 {
			continue
		}
		ok := true
		for _, r := range pre {
			if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') {
				ok = false
				break
			}
		}
		if ok {
			return k, true
		}
	}
	return "", false
}

// versionStringsTokens 把整段版本资源当 UTF-16LE 解码后按 \0 切成非空片段。
func versionStringsTokens(data []byte) []string {
	if len(data) < 2 {
		return nil
	}
	u := make([]uint16, len(data)/2)
	for i := range u {
		u[i] = binary.LittleEndian.Uint16(data[2*i:])
	}
	var tokens []string
	for _, t := range strings.Split(string(utf16.Decode(u)), "\x00") {
		if t = strings.TrimSpace(t); t != "" {
			tokens = append(tokens, t)
		}
	}
	return tokens
}
