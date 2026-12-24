package mediainfo

import (
	"bytes"
	"encoding/base64"
	"testing"
)

// ---- fixture 构造 ----

// img32 一段合法图片数据（≥32 字节、首字节非 0，过掉 parseAPIC/parseFlacPicture 的垃圾闸）
func img32() []byte { return bytes.Repeat([]byte{0xAB}, 40) }

func synchsafe(n int) []byte { // ID3 synchsafe 32 位（每字节高位置 0）
	return []byte{byte(n>>21) & 0x7f, byte(n>>14) & 0x7f, byte(n>>7) & 0x7f, byte(n) & 0x7f}
}

func be24(n int) []byte { return []byte{byte(n >> 16), byte(n >> 8), byte(n)} }

func be32(n int) []byte { return []byte{byte(n >> 24), byte(n >> 16), byte(n >> 8), byte(n)} }

// apicBody ID3 APIC/PIC 帧体：编码(1) + MIME(NUL) + 图片类型(1) + 描述(按编码终止) + 图片
func apicBody(enc byte, mime, desc string, img []byte) []byte {
	term := map[byte]int{0: 1, 1: 1, 2: 2}[enc]
	if term == 0 {
		term = 4 // utf-32（parseAPIC default 分支）
	}
	b := []byte{enc}
	b = append(b, mime...)
	b = append(b, 0) // MIME 终止
	b = append(b, 3) // 图片类型：封面（正面）
	b = append(b, desc...)
	for i := 0; i < term; i++ {
		b = append(b, 0) // 描述终止符
	}
	return append(b, img...)
}

// id3v2 组装完整 ID3v2 标签（帧头按规范：v2.2 = ID(3)+Size(3 大端) 无标志位；
// v2.3 = ID(4)+Size(4 大端)+Flags(2)；v2.4 = ID(4)+Size(4 synchsafe)+Flags(2)）。
// 头部 tagSize = 帧总长（帧头 + 帧体）。
func id3v2(ver byte, frameID string, body []byte, synchsafeSize bool) []byte {
	b := []byte{'I', 'D', '3', ver, 0, 0}
	idLen, sizeLen, flagsLen := 4, 4, 2
	if ver == 2 {
		idLen, sizeLen, flagsLen = 3, 3, 0
	}
	b = append(b, synchsafe(len(body)+idLen+sizeLen+flagsLen)...) // 头部标签长恒为 synchsafe
	b = append(b, frameID[:idLen]...)
	switch {
	case ver == 2:
		b = append(b, be24(len(body))...)
	case ver == 4 && synchsafeSize:
		b = append(b, synchsafe(len(body))...)
	default:
		b = append(b, be32(len(body))...)
	}
	for i := 0; i < flagsLen; i++ {
		b = append(b, 0) // Flags（解析器跳过不解读）
	}
	return append(b, body...)
}

// flacPicture FLAC PICTURE 块体：类型(4) + MIME长(4) + MIME + 描述长(4) + 描述 + 宽高深色(16) + 图片
func flacPicture(mime, desc string, img []byte) []byte {
	b := be32(3) // 类型：封面（正面）
	b = append(b, be32(len(mime))...)
	b = append(b, mime...)
	b = append(b, be32(len(desc))...)
	b = append(b, desc...)
	b = append(b, make([]byte, 16)...) // 宽/高/位深/色数
	return append(b, img...)
}

// metaBlock FLAC 元数据块：首字节 typ(|0x80=末块) + 24 位长 + 载荷
func metaBlock(typ byte, last bool, payload []byte) []byte {
	t := typ
	if last {
		t |= 0x80
	}
	b := []byte{t}
	b = append(b, be24(len(payload))...)
	return append(b, payload...)
}

func flacFile(blocks ...[]byte) []byte {
	b := []byte("fLaC")
	for _, blk := range blocks {
		b = append(b, blk...)
	}
	return b
}

// oggFile OggS + 占位头 + METADATA_BLOCK_PICTURE=<base64(FLAC PICTURE 块体)> + NUL + 尾噪声
func oggFile(mime, desc string, img []byte) []byte {
	b := []byte("OggS\x00\x00\x00\x00\x01vendor\x00METADATA_BLOCK_PICTURE=")
	b = append(b, base64.StdEncoding.EncodeToString(flacPicture(mime, desc, img))...)
	b = append(b, 0)
	return append(b, []byte("TRACKNUMBER=1")...)
}

// ---- Extract：三容器正常路径 ----

func TestExtractID3(t *testing.T) {
	img := img32()
	// 类 JPEG 数据（SOI+APP0 形态，≥32 字节）：怪癖用例的期望产物
	jpegish := append([]byte{0xFF, 0xD8, 0xFF, 0xE0}, bytes.Repeat([]byte{0x4A}, 40)...)
	cases := []struct {
		name string
		file []byte
		mime string
		want []byte
	}{
		{"v2.3 APIC latin1 空描述", id3v2(3, "APIC", apicBody(0, "image/jpeg", "", img), false), "image/jpeg", img},
		{"v2.3 APIC utf-8 带描述", id3v2(3, "APIC", apicBody(1, "image/png", "封面", img), false), "image/png", img},
		{"v2.4 APIC synchsafe 帧长", id3v2(4, "APIC", apicBody(1, "image/jpeg", "front", img), true), "image/jpeg", img},
		{"v2.4 APIC utf-16 双NUL描述", id3v2(4, "APIC", apicBody(2, "image/jpeg", "封面", img), true), "image/jpeg", img},
		{"v2.3 非零 Flags（分组）被跳过", withFlags(id3v2(3, "APIC", apicBody(1, "image/jpeg", "f", img), false), 0x20), "image/jpeg", img},
		// v2.2 真实 PIC 帧体无 MIME 字段（format+type+desc+data），现实现按 APIC 布局
		// 解析帧体（历史怪癖，纯移动不修正）——fixture 按现行为构造，锁定语义
		{"v2.2 PIC 帧（3+3 帧头无标志位）", id3v2(2, "PIC", apicBody(0, "image/jpeg", "", img), false), "image/jpeg", img},
		{"多帧标签中取 APIC（前有 TIT2）", multiFrameID3(t, img), "image/jpeg", img},
		// 真实文件怪癖复现（2026-12-22 用户库实测）：enc=1 却把描述写成 UTF-16 BOM
		// `ff fe`+NUL，图片前多一个 NUL——魔数门控跳过前导 NUL 后应取到完整 JPEG
		{"真实怪癖：BOM描述+前导NUL跳过", id3v2(3, "APIC", apicBody(1, "image/jpeg", "\xff\xfe", concat([]byte{0}, jpegish)), false), "image/jpeg", jpegish},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			mime, data := Extract(c.file)
			if mime != c.mime || !bytes.Equal(data, c.want) {
				t.Fatalf("mime=%q dataEqual=%v，期望 mime=%q", mime, bytes.Equal(data, c.want), c.mime)
			}
		})
	}
}

// concat 小工具
func concat(parts ...[]byte) []byte {
	var b []byte
	for _, p := range parts {
		b = append(b, p...)
	}
	return b
}

// id3v2Frame 单个完整帧（帧头 ID(4)+Size(4)+Flags(2)；v2.4 Size 为 synchsafe）
func id3v2Frame(ver byte, frameID string, body []byte) []byte {
	b := []byte(frameID)
	if ver == 4 {
		b = append(b, synchsafe(len(body))...)
	} else {
		b = append(b, be32(len(body))...)
	}
	return append(append(b, 0, 0), body...) // Flags(2)=0
}

// withFlags 给单帧 v2.3 标签置非零 Flags（帧头 = 10 字节标签头 + ID(4) + Size(4) → Flags 在偏移 18）
func withFlags(f []byte, v byte) []byte {
	f = append([]byte{}, f...)
	f[18], f[19] = v, 0
	return f
}

// multiFrameID3 头部 tagSize 覆盖 TIT2+APIC 两帧的完整 v2.3 标签
func multiFrameID3(t *testing.T, img []byte) []byte {
	t.Helper()
	tit2 := id3v2Frame(3, "TIT2", []byte{0, 0, 0, 3, 't', 'i', 't'})
	apic := id3v2Frame(3, "APIC", apicBody(1, "image/jpeg", "", img))
	b := []byte{'I', 'D', '3', 3, 0, 0}
	b = append(b, synchsafe(len(tit2)+len(apic))...)
	return append(append(b, tit2...), apic...)
}

func TestExtractFLAC(t *testing.T) {
	img := img32()
	stream := metaBlock(0, false, []byte{1, 2, 3, 4}) // STREAM_INFO 占位块
	mime, data := Extract(flacFile(stream, metaBlock(6, true, flacPicture("image/jpeg", "cover", img))))
	if mime != "image/jpeg" || !bytes.Equal(data, img) {
		t.Fatalf("mime=%q dataEqual=%v", mime, bytes.Equal(data, img))
	}
}

func TestExtractOGG(t *testing.T) {
	img := img32()
	mime, data := Extract(oggFile("image/png", "", img))
	if mime != "image/png" || !bytes.Equal(data, img) {
		t.Fatalf("mime=%q dataEqual=%v", mime, bytes.Equal(data, img))
	}
}

// ---- 畸形/截断/边界：一律安全返回 nil，不 panic ----

func TestExtractMalformed(t *testing.T) {
	img := img32()
	validID3 := id3v2(3, "APIC", apicBody(1, "image/jpeg", "d", img), false)

	// APIC 描述无终止符（descEnd 缺陷修复回归 fixture：修复前会从 body 起点误切垃圾）
	noTerm := []byte{1}
	noTerm = append(noTerm, "image/jpeg"...)
	noTerm = append(noTerm, 0, 3)
	noTerm = append(noTerm, []byte("no-terminator-here-payload-xxxxxxxxxxxxx")...)
	noTerm = append(noTerm, img...)

	cases := []struct {
		name string
		in   []byte
	}{
		{"空输入", nil},
		{"非容器 RIFF", []byte("RIFF\x00\x00\x00\x00WAVE####")},
		{"ID3 头不足 10 字节", []byte("ID3\x03\x00\x00\x00\x00")},
		{"ID3 版本越界 v1", []byte{'I', 'D', '3', 1, 0, 0, 0, 0, 0, 0}},
		{"ID3 版本越界 v5", []byte{'I', 'D', '3', 5, 0, 0, 0, 0, 0, 0}},
		{"ID3 文件截断（尾部帧体缺失）", validID3[:len(validID3)-20]},
		{"ID3 tagSize 谎报超大", concat([]byte{'I', 'D', '3', 3, 0, 0}, synchsafe(0x0FFFFFFF))},
		{"ID3 帧长谎报超大（截断处）", concat(validID3[:14], []byte{0x7f, 0xff, 0xff})},
		{"ID3 无 APIC 帧（TIT2 文本帧）", id3v2(3, "TIT2", []byte{0, 0, 0, 3, 't', 'i', 't'}, false)},
		{"ID3 帧后填充区即止（tagSize 含 padding）", func() []byte {
			tit2 := id3v2Frame(3, "TIT2", []byte{0, 0, 0, 1, 'x'})
			pad := []byte{0, 0, 0, 0}
			return concat([]byte{'I', 'D', '3', 3, 0, 0}, synchsafe(len(tit2)+len(pad)), tit2, pad)
		}()},
		{"FLAC 无 PICTURE 块", flacFile(metaBlock(0, true, []byte{9, 9}))},
		{"FLAC 块长超出文件（截断）", flacFile([]byte{0x86, 0x7f, 0xff, 0xff, 1, 2, 3})},
		{"FLAC 零长块", flacFile([]byte{0x00, 0, 0, 0})},
		{"FLAC PICTURE 体过短", flacFile(metaBlock(6, true, []byte{1, 2, 3}))},
		{"OGG 无键", concat([]byte("OggS"), []byte("METADATA_TITLE=x"))},
		{"OGG base64 非法", concat([]byte("OggS"), []byte("METADATA_BLOCK_PICTURE=!!!not b64!!!"))},
		{"OGG base64 解码后过短", concat([]byte("OggS"), []byte("METADATA_BLOCK_PICTURE="), []byte(base64.StdEncoding.EncodeToString([]byte{1, 2})))},
		{"APIC 图片 <32 字节", id3v2(3, "APIC", apicBody(1, "image/jpeg", "d", []byte{0xAB, 0xCD}), false)},
		{"APIC 图片首字节 0（非魔数，不跳过）", id3v2(3, "APIC", apicBody(1, "image/jpeg", "d", concat([]byte{0}, img32()[1:])), false)},
		{"APIC 图片全零", id3v2(3, "APIC", apicBody(1, "image/jpeg", "d", make([]byte, 64)), false)},
		{"APIC 前导NUL后接非魔数垃圾", id3v2(3, "APIC", apicBody(1, "image/jpeg", "d", concat([]byte{0, 0}, bytes.Repeat([]byte{0x4A}, 40))), false)},
		{"APIC MIME 为空", id3v2(3, "APIC", apicBody(1, "", "d", img), false)},
		{"APIC 描述无终止符", id3v2(3, "APIC", noTerm, false)},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			mime, data := Extract(c.in)
			if mime != "" || data != nil {
				t.Fatalf("期望 nil，实际 mime=%q len(data)=%d", mime, len(data))
			}
		})
	}
}

// TestExtractAllPrefixes 合法文件的所有前缀截断都不得 panic（serveCover 只读 4MB 头部，
// 大文件被截断是常态路径）
func TestExtractAllPrefixes(t *testing.T) {
	img := img32()
	files := [][]byte{
		id3v2(4, "APIC", apicBody(1, "image/jpeg", "front cover", img), true),
		flacFile(metaBlock(0, false, []byte{1, 2, 3, 4}), metaBlock(6, true, flacPicture("image/png", "c", img))),
		oggFile("image/jpeg", "", img),
	}
	for i, f := range files {
		for n := 0; n <= len(f); n++ {
			Extract(f[:n]) // 只断言不 panic；结果允许 nil
		}
		if i == 0 {
			// sanity：完整 fixture 必须能解出（防止 fixture 本身退化成全 nil 空转）
			if mime, data := Extract(f); mime == "" || data == nil {
				t.Fatal("完整 fixture 解不出封面，fixture 失效")
			}
		}
	}
}

// ---- 内部解析器直接边界（同包白盒）----

func TestParseAPICDirect(t *testing.T) {
	img := img32()
	if _, d := parseAPIC(nil); d != nil {
		t.Fatal("nil 输入应为 nil")
	}
	if _, d := parseAPIC([]byte{1, 2, 3}); d != nil {
		t.Fatal("过短输入应为 nil")
	}
	mime, d := parseAPIC(apicBody(0, "image/jpeg", "", img))
	if mime != "image/jpeg" || !bytes.Equal(d, img) {
		t.Fatal("enc=0 合法帧解析失败")
	}
	// MIME 无 NUL（截断帧体）→ nil，不能拿 0 当哨兵从 body 起点切垃圾
	truncated := []byte{1}
	truncated = append(truncated, "image/jpeg"...)
	truncated = append(truncated, 3)
	truncated = append(truncated, img...)
	if _, d := parseAPIC(truncated); d != nil {
		t.Fatalf("MIME 无终止符应返回 nil，实际 len=%d", len(d))
	}
}

func TestParseFlacPictureDirect(t *testing.T) {
	img := img32()
	if _, d := parseFlacPicture(nil); d != nil {
		t.Fatal("nil 输入应为 nil")
	}
	if _, d := parseFlacPicture(be32(3)); d != nil { // <8 字节
		t.Fatal("过短输入应为 nil")
	}
	if _, d := parseFlacPicture(concat(be32(3), be32(99999))); d != nil { // mimeLen 谎报越界
		t.Fatal("mimeLen 越界应返回 nil")
	}
	mime, d := parseFlacPicture(flacPicture("image/jpeg", "desc", img))
	if mime != "image/jpeg" || !bytes.Equal(d, img) {
		t.Fatal("合法 PICTURE 块解析失败")
	}
}
