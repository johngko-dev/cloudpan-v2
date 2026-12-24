// Package mediainfo 音频文件内嵌封面（cover art）的二进制解析：
// MP3（ID3v2.2-2.4 APIC/PIC 帧）、FLAC（元数据块类型 6 PICTURE）、
// OGG（Vorbis/Opus 注释头 METADATA_BLOCK_PICTURE，base64 的 FLAC PICTURE 块体）。
//
// 纯字节入 → 字节出：无 I/O、无全局状态、不依赖项目其他包，调用方自行决定
// 读多少头部（handler.serveCover 读 4MB）。所有解析对畸形/截断输入安全
// （边界防御齐全，绝不 panic），fixtures 见 mediainfo_test.go。
package mediainfo

import (
	"bytes"
	"encoding/base64"
)

// Extract 按容器魔数分发封面解析，返回 (声明的 MIME, 图片字节)；未找到返回 ("", nil)。
// 注意 MIME 是容器内声明值，可能与图片实际格式不符（调用方可按图片魔数复核，
// 见 handler.serveCoverBytes）。图片数据需 ≥32 字节且首字节非 0（过掉占位垃圾；
// 真实打标器有时在图片前多写前导 NUL——其后紧跟已知图片魔数时自动跳过）。
func Extract(b []byte) (string, []byte) {
	switch {
	case len(b) >= 10 && b[0] == 'I' && b[1] == 'D' && b[2] == '3':
		return extractID3Cover(b)
	case len(b) >= 4 && b[0] == 'f' && b[1] == 'L' && b[2] == 'a' && b[3] == 'C':
		return extractFlacCover(b)
	case len(b) >= 4 && b[0] == 'O' && b[1] == 'g' && b[2] == 'g' && b[3] == 'S':
		return extractOggCover(b)
	}
	return "", nil
}

// extractID3Cover 遍历 ID3v2 标签找 APIC 帧。帧头按官方规范（id3.org/id3v2.3.0 §4；
// v2.4 同构、Size 改 synchsafe）：
//
//	v2.2：ID(3) + Size(3, 大端)，无标志位
//	v2.3：ID(4) + Size(4, 大端) + Flags(2)
//	v2.4：ID(4) + Size(4, synchsafe) + Flags(2)
//
// Size = 帧体长（不含帧头）。Flags 语义不解读（unsync/压缩/长度指示符野外极罕见，
// 维持既有行为直接跳过）；填充区（ID 首字节 0）即止。
// 【2026-12-22 缺陷修复】原实现把 v2.3+ 的 Size 当 3 字节读且不跳标志位——真实文件
// Size 恒读成 0 → 立即 break，MP3 封面提取一直无效；按规范构造 fixtures 的测试网揪出。
func extractID3Cover(b []byte) (string, []byte) {
	if b[3] < 2 || b[3] > 4 {
		return "", nil
	}
	tagSize := int(b[6])<<21 | int(b[7])<<14 | int(b[8])<<7 | int(b[9]) // synchsafe
	end := 10 + tagSize
	if end > len(b) {
		end = len(b)
	}
	ver := b[3]
	idLen, sizeLen, flagsLen := 4, 4, 2
	if ver == 2 {
		idLen, sizeLen, flagsLen = 3, 3, 0
	}
	hdr := idLen + sizeLen + flagsLen
	p := 10
	for p < end {
		if p+hdr > end {
			break
		}
		id := b[p : p+idLen]
		if id[0] == 0 { // 进入填充区
			break
		}
		sizeBytes := b[p+idLen : p+idLen+sizeLen]
		var size int
		if ver == 4 {
			for _, x := range sizeBytes { // v2.4: synchsafe（每字节高位置 0）
				size = size<<7 + int(x&0x7f)
			}
		} else {
			for _, x := range sizeBytes { // v2.2/v2.3: 大端
				size = size<<8 + int(x)
			}
		}
		if size <= 0 || p+hdr+size > end {
			break
		}
		if (string(id) == "PIC" && ver == 2) || (string(id) == "APIC" && ver >= 3) {
			return parseAPIC(b[p+hdr : p+hdr+size])
		}
		p += hdr + size
	}
	return "", nil
}

// parseAPIC 帧体：编码(1) + MIME(NUL 结尾) + 图片类型(1) + 描述(按编码定终止符) + 图片数据
func parseAPIC(body []byte) (string, []byte) {
	if len(body) < 5 {
		return "", nil
	}
	enc := body[0]
	i := 1
	for i < len(body) && body[i] != 0 {
		i++
	}
	if i >= len(body) {
		return "", nil
	}
	mime := string(body[1:i])
	i += 2           // NUL + 图片类型
	var descEnd = -1 // 未找到终止符保持 -1（畸形输入 → nil，不能拿 0 当哨兵切出垃圾）
	term := 1
	switch enc {
	case 0, 1:
		term = 1 // latin1 / utf-8: 单 NUL
	case 2:
		term = 2 // utf-16: 双 NUL
	default:
		term = 4 // utf-32: 四 NUL
	}
	for j := i; j+term <= len(body); j += term {
		z := true
		for k := 0; k < term; k++ {
			if body[j+k] != 0 {
				z = false
				break
			}
		}
		if z {
			descEnd = j
			break
		}
	}
	if descEnd < 0 {
		return "", nil
	}
	data := body[descEnd+term:]
	// 真实打标器怪癖容忍：图片数据前可能多写前导 NUL（2026-12-22 用户真实文件实测：
	// enc=1 却把描述写成 UTF-16 BOM `ff fe`+NUL，图片以 `00 ff d8 …` 开头）。
	// 仅当跳过后剩余部分以已知图片魔数开头才跳过——垃圾闸（首字节非 0 + ≥32 字节）
	// 对其余输入保持原样，不放宽误判面。
	if len(data) > 0 && data[0] == 0 {
		i := 0
		for i < len(data) && data[i] == 0 {
			i++
		}
		if i > 0 && i < len(data) && hasImageMagic(data[i:]) {
			data = data[i:]
		}
	}
	if mime == "" || len(data) < 32 || data[0] == 0 {
		return "", nil
	}
	return mime, data
}

// hasImageMagic 数据开头是否为已知图片容器魔数（JPEG/PNG/GIF/BMP/WEBP）
func hasImageMagic(d []byte) bool {
	switch {
	case len(d) >= 3 && d[0] == 0xFF && d[1] == 0xD8 && d[2] == 0xFF: // JPEG SOI+次标记
		return true
	case len(d) >= 4 && d[0] == 0x89 && d[1] == 'P' && d[2] == 'N' && d[3] == 'G':
		return true
	case len(d) >= 3 && d[0] == 'G' && d[1] == 'I' && d[2] == 'F':
		return true
	case len(d) >= 2 && d[0] == 'B' && d[1] == 'M':
		return true
	case len(d) >= 12 && string(d[0:4]) == "RIFF" && string(d[8:12]) == "WEBP":
		return true
	}
	return false
}

// extractFlacCover 遍历 FLAC 元数据块，提取类型 6（PICTURE）
func extractFlacCover(b []byte) (string, []byte) {
	p := 4
	for p+4 <= len(b) {
		last := b[p]&0x80 != 0
		typ := b[p] & 0x7f
		blen := int(b[p+1])<<16 | int(b[p+2])<<8 | int(b[p+3])
		if blen <= 0 || p+4+blen > len(b) {
			break
		}
		if typ == 6 {
			return parseFlacPicture(b[p+4 : p+4+blen])
		}
		if last {
			break
		}
		p += 4 + blen
	}
	return "", nil
}

// parseFlacPicture PICTURE 块体：类型(4) + MIME长(4) + MIME + 描述长(4) + 描述 + 宽(4) + 高(4) + 位深(4) + 色数(4) + 图片数据
// 【2026-12-22 缺陷修复】原实现漏加描述长字段自身的 4 字节，返回的图片带最多 4 字节
// 描述尾部前缀（FLAC/OGG 封面一直损坏）；测试网揪出。
func parseFlacPicture(body []byte) (string, []byte) {
	be32 := func(p int) int { return int(body[p])<<24 | int(body[p+1])<<16 | int(body[p+2])<<8 | int(body[p+3]) }
	if len(body) < 8 {
		return "", nil
	}
	mimeLen := be32(4)
	if 8+mimeLen+4 > len(body) {
		return "", nil
	}
	mime := string(body[8 : 8+mimeLen])
	p := 8 + mimeLen + 4 + be32(8+mimeLen) + 16 // 描述长字段(4) + 描述 + 宽/高/位深/色数(16)
	if p > len(body) {
		return "", nil
	}
	if mime == "" || len(body[p:]) < 32 {
		return "", nil
	}
	return mime, body[p:]
}

// extractOggCover 在 Vorbis/Opus 注释头中查找 METADATA_BLOCK_PICTURE（base64 编码的 FLAC PICTURE 块体）
func extractOggCover(b []byte) (string, []byte) {
	const key = "METADATA_BLOCK_PICTURE="
	idx := bytes.Index(b, []byte(key))
	if idx < 0 {
		return "", nil
	}
	start := idx + len(key)
	end := start // 注释字段以 NUL 分隔，base64 数据本身不含 NUL
	for end < len(b) && b[end] != 0 {
		end++
	}
	raw, err := base64.StdEncoding.DecodeString(string(b[start:end]))
	if err != nil || len(raw) < 8 {
		return "", nil
	}
	return parseFlacPicture(raw)
}
