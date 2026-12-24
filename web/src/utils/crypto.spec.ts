import { describe, it, expect } from 'vitest'
import CryptoJS from 'crypto-js'
import {
  genEncSalt,
  encEncryptBytes,
  encDecryptBytes,
  encDecryptText
} from './crypto'

// 端到端加密分享（AGENTS.md 安全红线：PBKDF2 10 万轮，密钥不过服务端）。
// 现行格式 v2 = AES-256-CTR + HMAC-SHA256（encrypt-then-MAC，AEAD 完整性）；
// 旧格式 v1 = AES-256-CBC + PKCS7（无完整性，只读兼容）。密钥派生/加密都在客户端。
// 这里只验证客户端加解密的正确性与二进制安全性，不涉及传输层。

function bytes(n: number, seed = 1): Uint8Array {
  const a = new Uint8Array(n)
  for (let i = 0; i < n; i++) a[i] = (i * 31 + seed) & 0xff
  return a
}

function wordsFromBytes(b: Uint8Array): CryptoJS.lib.WordArray {
  const words: number[] = []
  for (let i = 0; i < b.length; i += 4) {
    let w = 0
    for (let j = 0; j < 4; j++) {
      const x = b[i + j]
      if (x !== undefined) w |= x << (24 - j * 8)
    }
    words.push(w >>> 0)
  }
  return CryptoJS.lib.WordArray.create(words, b.length)
}

/** 复刻 v1 历史实现（CBC+PKCS7、256bit 派生、b64(iv):b64(ct) 无前缀）——加密端已只产 v2，
 *  兼容路径的测试密文只能在此按历史算法逐位重建 */
function makeV1Cipher(password: string, saltB64: string, data: Uint8Array): string {
  const key = CryptoJS.PBKDF2(password, CryptoJS.enc.Base64.parse(saltB64), { keySize: 8, iterations: 100000 })
  const iv = CryptoJS.lib.WordArray.random(16)
  const ct = CryptoJS.AES.encrypt(wordsFromBytes(data), key, { iv, mode: CryptoJS.mode.CBC, padding: CryptoJS.pad.Pkcs7 }).ciphertext
  return CryptoJS.enc.Base64.stringify(iv) + ':' + CryptoJS.enc.Base64.stringify(ct)
}

describe('crypto(E2E 分享)', () => {
  it('genEncSalt 生成 16 字节盐（base64 24 字符且互不相同）', () => {
    const s1 = genEncSalt()
    const s2 = genEncSalt()
    expect(s1).toHaveLength(24)
    expect(s2).toHaveLength(24)
    expect(s1).not.toBe(s2)
  })

  it('二进制往返一致（含 0x00/0xff 等边界字节）', () => {
    const salt = genEncSalt()
    const data = new Uint8Array([0, 1, 255, 254, 0, 127, 128, 0])
    const ct = encEncryptBytes('1234', salt, data)
    const out = encDecryptBytes(ct, '1234', salt)
    expect(Array.from(out)).toEqual(Array.from(data))
  })

  it('v2 密文格式为 v2:base64(iv):base64(ct):base64(mac)，IV 每次随机', () => {
    const salt = genEncSalt()
    const data = bytes(32)
    const c1 = encEncryptBytes('pw', salt, data)
    const c2 = encEncryptBytes('pw', salt, data)
    expect(c1.startsWith('v2:')).toBe(true)
    expect(c1).toMatch(/^v2:[^:]+:[^:]+:[^:]+$/)
    expect(c1.split(':')[1]).toHaveLength(24) // 16B → base64 24 字符
    expect(c1.split(':')[3]).toHaveLength(44) // 32B HMAC → base64 44 字符
    expect(c1).not.toBe(c2) // 随机 IV
  })

  it('空数据往返一致（CTR+NoPadding 边界）', () => {
    const salt = genEncSalt()
    const out = encDecryptBytes(encEncryptBytes('pw', salt, new Uint8Array(0)), 'pw', salt)
    expect(out.length).toBe(0)
  })

  it('大文件分块往返一致（跨 WordArray 边界）', () => {
    const salt = genEncSalt()
    const data = bytes(70000)
    const out = encDecryptBytes(encEncryptBytes('pw', salt, data), 'pw', salt)
    expect(out.length).toBe(data.length)
    expect(out[69999]).toBe(data[69999])
  })

  it('密码错误时抛错（v2 HMAC 校验失败，确定性拒绝而非乱码）', () => {
    const salt = genEncSalt()
    const ct = encEncryptBytes('right', salt, bytes(48))
    expect(() => encDecryptBytes(ct, 'wrong', salt)).toThrow(/密码错误或内容被篡改/)
  })

  it('盐不同则同一密码解不出原文（派生密钥不同 → MAC 必失败）', () => {
    const data = bytes(48)
    const ct = encEncryptBytes('pw', genEncSalt(), data)
    expect(() => encDecryptBytes(ct, 'pw', genEncSalt())).toThrow()
  })

  it('篡改密文任何部分都抛错（完整性：这是 v1 CBC 做不到的）', () => {
    const salt = genEncSalt()
    const data = bytes(48)
    const ct = encEncryptBytes('pw', salt, data)
    const [pre, ivB64, ctB64, macB64] = ct.split(':')
    expect(pre).toBe('v2')
    // 改 ct 一个 base64 字符（仍是合法 base64 字母表内）
    const flipped = ctB64.slice(0, 4) + (ctB64[4] === 'A' ? 'B' : 'A') + ctB64.slice(5)
    expect(() => encDecryptBytes([pre, ivB64, flipped, macB64].join(':'), 'pw', salt)).toThrow(/密码错误或内容被篡改/)
    // 改 mac 一个字符
    const mflip = macB64.slice(0, 4) + (macB64[4] === 'A' ? 'B' : 'A') + macB64.slice(5)
    expect(() => encDecryptBytes([pre, ivB64, ctB64, mflip].join(':'), 'pw', salt)).toThrow()
    // 改 iv 一个字符
    const iflip = ivB64.slice(0, 4) + (ivB64[4] === 'A' ? 'B' : 'A') + ivB64.slice(5)
    expect(() => encDecryptBytes([pre, iflip, ctB64, macB64].join(':'), 'pw', salt)).toThrow()
    // 段数不对
    expect(() => encDecryptBytes([pre, ivB64, ctB64].join(':'), 'pw', salt)).toThrow()
  })

  it('密文缺少分隔符时报错', () => {
    expect(() => encDecryptBytes('not-a-cipher', 'pw', genEncSalt())).toThrow()
  })

  it('v1 旧格式（CBC）只读兼容：历史密文可解出原文', () => {
    const salt = genEncSalt()
    const text = '旧版分享 📦 兼容'
    const v1 = makeV1Cipher('pw', salt, new TextEncoder().encode(text))
    expect(v1.startsWith('v2:')).toBe(false)
    expect(encDecryptText(v1, 'pw', salt)).toBe(text)
    // 二进制同样兼容
    const data = bytes(40)
    expect(Array.from(encDecryptBytes(makeV1Cipher('pw', salt, data), 'pw', salt))).toEqual(Array.from(data))
  })

  it('v1 密码错误时绝不出原文（可能乱码或抛错——v1 无完整性，宽容断言）', () => {
    const salt = genEncSalt()
    const data = bytes(48)
    const v1 = makeV1Cipher('right', salt, data)
    let out: Uint8Array | null = null
    try {
      out = encDecryptBytes(v1, 'wrong', salt)
    } catch {
      out = null
    }
    if (out) expect(Array.from(out)).not.toEqual(Array.from(data))
  })

  it('UTF-8 文本往返一致（中文/emoji）', () => {
    const salt = genEncSalt()
    const text = '云盘 E2E 加密 🔐 分享'
    const ct = encEncryptBytes('pw', salt, new TextEncoder().encode(text))
    expect(encDecryptText(ct, 'pw', salt)).toBe(text)
  })
})