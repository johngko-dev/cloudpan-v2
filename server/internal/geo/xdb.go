// xdb.go — ip2region xdb 格式的纯 Go 只读 searcher（从官方 C binding 移植）。
// 官方仓库无 Go 绑定，xdb 格式简单稳定（向量索引 + 段索引二分 + 数据区），
// 整文件 go:embed 后全程内存操作、零 IO、零外部依赖。
//
// 文件格式（binding/c/xdb_api.h + xdb_searcher.c，v3.19 实测核对）：
//   [0:256]    头部：version(u16)=3, index_policy(u16)=1(向量索引), created_at(u32),
//              start_index_ptr(u32), end_index_ptr(u32), ip_version(u16)=4,
//              runtime_ptr_bytes(u16)=4
//   [256:...)  向量索引：256×256 格 × 8 字节（按 IP 前两个八位组寻址），
//              每格 = 段索引块起点 s_ptr(u32) + 终点 e_ptr(u32)
//   段索引项   v4 每项 14 字节 = ip起(4) + ip止(4) + 数据长(u16) + 数据指针(u32)，
//              块内按 IP 二分查找
//   数据区     data_ptr 起 data_len 字节 = 地域串（'|' 分隔，UTF-8）
//
// 数据文件：ip2region（Apache-2.0 OR MIT 双许可，Copyright The Ip2Region Authors），
// 见 data/README-GEO.md 的版本与更新说明。
package geo

import (
	_ "embed"
	"encoding/binary"
	"errors"
	"fmt"
	"net"
)

//go:embed data/ip2region_v4.xdb
var xdbV4Raw []byte

const (
	xdbHeaderLen    = 256
	xdbVecIdxCols   = 256
	xdbVecIdxSize   = 8 // 每格 8 字节：s_ptr(u32) + e_ptr(u32)
	xdbSegIdxSizeV4 = 14 // 4+4+2+4（v4）
)

var errXDBUnavailable = errors.New("geo: xdb 数据不可用")

type xdbV4 struct{ buf []byte }

// loadV4 校验头部并缓存整文件。embed 数据驻留二进制 .rodata，不产生运行时拷贝。
func loadV4() (*xdbV4, error) {
	b := xdbV4Raw
	minLen := xdbHeaderLen + xdbVecIdxCols*xdbVecIdxCols*xdbVecIdxSize
	if len(b) < minLen {
		return nil, fmt.Errorf("%w: 文件过短 %d", errXDBUnavailable, len(b))
	}
	if v := binary.LittleEndian.Uint16(b[0:2]); v != 2 && v != 3 {
		return nil, fmt.Errorf("%w: 不支持的 xdb 版本 %d", errXDBUnavailable, v)
	}
	if p := binary.LittleEndian.Uint16(b[2:4]); p != 1 {
		return nil, fmt.Errorf("%w: 不支持的索引策略 %d（需向量索引）", errXDBUnavailable, p)
	}
	if iv := binary.LittleEndian.Uint16(b[16:18]); iv != 4 {
		return nil, fmt.Errorf("%w: 数据为 ip_version=%d，非 IPv4 库", errXDBUnavailable, iv)
	}
	return &xdbV4{buf: b}, nil
}

// search 返回 IP 的地域串；未命中/无数据返回 ok=false。
// 所有偏移做边界防御（官方 C 注释亦提示损坏文件可能越界）。
func (x *xdbV4) search(ip net.IP) (string, bool) {
	v4 := ip.To4()
	if v4 == nil || x == nil {
		return "", false
	}
	idx := xdbHeaderLen + int(v4[0])*xdbVecIdxCols*xdbVecIdxSize + int(v4[1])*xdbVecIdxSize
	if idx+xdbVecIdxSize > len(x.buf) {
		return "", false
	}
	sPtr := int(binary.LittleEndian.Uint32(x.buf[idx:]))
	ePtr := int(binary.LittleEndian.Uint32(x.buf[idx+4:]))
	// 零指针 = 该 /16 前缀无数据段（官方语义：返回空串）
	if sPtr == 0 || ePtr == 0 || sPtr >= ePtr || ePtr > len(x.buf) {
		return "", false
	}
	l, h := 0, (ePtr-sPtr)/xdbSegIdxSizeV4
	for l <= h {
		m := (l + h) / 2
		p := sPtr + m*xdbSegIdxSizeV4
		if p+xdbSegIdxSizeV4 > len(x.buf) {
			return "", false
		}
		// ⚠️ 段索引里的 IP 以小端（八位组倒序）存储——官方 C/Python 实现均按
		// 「输入大端 vs 索引小端逐位反序比较」处理（_v4_sub_compare），直接
		// bytes.Compare 会全部失配。
		switch {
		case compareV4LE(v4, x.buf[p:p+4]) < 0:
			h = m - 1
		case compareV4LE(v4, x.buf[p+4:p+8]) > 0:
			l = m + 1
		default:
			dataLen := int(binary.LittleEndian.Uint16(x.buf[p+8 : p+10]))
			dataPtr := int(binary.LittleEndian.Uint32(x.buf[p+10 : p+14]))
			if dataLen == 0 || dataPtr < xdbHeaderLen || dataPtr+dataLen > len(x.buf) {
				return "", false
			}
			return string(x.buf[dataPtr : dataPtr+dataLen]), true
		}
	}
	return "", false
}

// compareV4LE 输入 IP（大端 4 字节）与段索引存储（小端 4 字节 = 八位组倒序）比较。
func compareV4LE(ip []byte, segLE []byte) int {
	for i := 0; i < 4; i++ {
		if ip[i] < segLE[3-i] {
			return -1
		}
		if ip[i] > segLE[3-i] {
			return 1
		}
	}
	return 0
}