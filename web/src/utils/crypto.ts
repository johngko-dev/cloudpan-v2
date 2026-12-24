// 端到端加密分享（客户端加密，服务端只存密文）
//
// 密钥派生：PBKDF2-SHA256(提取码, salt, 100000 次)
// 密文格式带版本前缀，解密端按前缀分派——旧分享链接在有效期内仍可打开，新分享一律 v2：
//
//   v2（当前，加密唯一产出）：PBKDF2 派生 512bit 拆双密钥（前 256=加密、后 256=认证），
//        AES-256-CTR 加密 + HMAC-SHA256 encrypt-then-MAC。这是 GCM 级别的 AEAD 等价实现
//        （crypto-js 核心库无 GCM 模式；CTR+HMAC 提供同等的"篡改即报错"完整性，且保持
//        同步调用、不依赖安全上下文——http 部署下 crypto.subtle 不可用也能工作）。
//        格式 = 'v2:' + base64(iv) + ':' + base64(ct) + ':' + base64(mac)
//        mac 输入 = 'v2'（2 个 ASCII 字节）+ iv + ct——绑定版本，防格式降级改写。
//   v1（历史格式，只读兼容，不再产出）：AES-256-CBC + PKCS7，随机 16B IV，
//        格式 = base64(iv) + ':' + base64(ct)（无前缀）。无完整性保护（当年决策的局限），
//        密码错误可能解出乱码而非报错。
//
// 盐由属主浏览器生成（16B 随机），随分享创建提交服务端保存（盐可公开，仅参与派生）
import CryptoJS from 'crypto-js'

const ITERATIONS = 100000
const V2_PREFIX = 'v2:'
const V2_TAG = Uint8Array.from([0x76, 0x32]) // 'v2'

/** 生成 16 字节随机盐（base64，24 字符） */
export function genEncSalt(): string {
  return CryptoJS.enc.Base64.stringify(CryptoJS.lib.WordArray.random(16))
}

/** v1 派生：256bit 单密钥（CBC 加密用）——只用于解密旧格式，必须与历史实现逐位一致 */
function deriveKeyV1(password: string, saltB64: string): CryptoJS.lib.WordArray {
  return CryptoJS.PBKDF2(password, CryptoJS.enc.Base64.parse(saltB64), {
    keySize: 8, // 256 bit
    iterations: ITERATIONS
  })
}

/** v2 派生：512bit 拆双密钥——加密密钥与认证密钥分离（AEAD 标准做法，避免密钥复用） */
function deriveKeyV2(password: string, saltB64: string): { enc: Uint8Array; mac: Uint8Array } {
  const full = CryptoJS.PBKDF2(password, CryptoJS.enc.Base64.parse(saltB64), {
    keySize: 16, // 512 bit
    iterations: ITERATIONS
  })
  const bytes = bytesFromWords(full) // 64 字节
  return { enc: bytes.slice(0, 32), mac: bytes.slice(32, 64) }
}

function wordsFromBytes(bytes: Uint8Array): CryptoJS.lib.WordArray {
  // crypto-js WordArray 约定：每 32bit 字内字节为大端（首字节在最高位），与 bytesFromWords 对称
  const words: number[] = []
  for (let i = 0; i < bytes.length; i += 4) {
    let w = 0
    for (let j = 0; j < 4; j++) {
      const b = bytes[i + j]
      if (b !== undefined) w |= b << (24 - j * 8)
    }
    words.push(w >>> 0)
  }
  return CryptoJS.lib.WordArray.create(words, bytes.length)
}

function bytesFromWords(wa: CryptoJS.lib.WordArray): Uint8Array {
  const out = new Uint8Array(wa.sigBytes)
  for (let i = 0; i < wa.sigBytes; i++) {
    out[i] = (wa.words[i >>> 2] >>> (24 - (i % 4) * 8)) & 0xff
  }
  return out
}

function concatBytes(...parts: Uint8Array[]): Uint8Array {
  let n = 0
  for (const p of parts) n += p.length
  const out = new Uint8Array(n)
  let o = 0
  for (const p of parts) { out.set(p, o); o += p.length }
  return out
}

/** 常数时间比较（MAC 校验用，防时序侧信道） */
function timingSafeEqual(a: Uint8Array, b: Uint8Array): boolean {
  if (a.length !== b.length) return false
  let diff = 0
  for (let i = 0; i < a.length; i++) diff |= a[i] ^ b[i]
  return diff === 0
}

/** v2 MAC 输入：'v2' 版本标记 + iv + ct（encrypt-then-MAC，覆盖密文与 IV） */
function v2MacInput(ivBytes: Uint8Array, ctBytes: Uint8Array): Uint8Array {
  return concatBytes(V2_TAG, ivBytes, ctBytes)
}

/** 加密任意字节流（二进制安全）→ v2 格式 'v2:base64(iv):base64(ct):base64(mac)' */
export function encEncryptBytes(password: string, saltB64: string, data: Uint8Array): string {
  const { enc, mac } = deriveKeyV2(password, saltB64)
  const iv = CryptoJS.lib.WordArray.random(16)
  const ct = CryptoJS.AES.encrypt(wordsFromBytes(data), wordsFromBytes(enc), {
    iv, mode: CryptoJS.mode.CTR, padding: CryptoJS.pad.NoPadding // CTR 是流模式，无需填充
  }).ciphertext
  const ivBytes = bytesFromWords(iv)
  const ctBytes = bytesFromWords(ct)
  const macWa = CryptoJS.HmacSHA256(wordsFromBytes(v2MacInput(ivBytes, ctBytes)), wordsFromBytes(mac))
  return V2_PREFIX + CryptoJS.enc.Base64.stringify(iv) + ':' +
    CryptoJS.enc.Base64.stringify(ct) + ':' + CryptoJS.enc.Base64.stringify(macWa)
}

/** v2 解密：先验 HMAC（密码错误/篡改/截断一律抛错），再 CTR 解密 */
function encDecryptV2(cipherText: string, password: string, saltB64: string): Uint8Array {
  const parts = cipherText.slice(V2_PREFIX.length).split(':')
  if (parts.length !== 3) throw new Error('密文格式错误')
  const { enc, mac } = deriveKeyV2(password, saltB64)
  const iv = CryptoJS.enc.Base64.parse(parts[0])
  const ct = CryptoJS.enc.Base64.parse(parts[1])
  const macGiven = CryptoJS.enc.Base64.parse(parts[2])
  const macCalc = CryptoJS.HmacSHA256(
    wordsFromBytes(v2MacInput(bytesFromWords(iv), bytesFromWords(ct))),
    wordsFromBytes(mac)
  )
  if (!timingSafeEqual(bytesFromWords(macCalc), bytesFromWords(macGiven))) {
    throw new Error('密文校验失败：密码错误或内容被篡改')
  }
  // @types/crypto-js 把入参声明为完整 CipherParams，但运行时接受 { ciphertext } 简对象——局部窄化
  const p = CryptoJS.AES.decrypt({ ciphertext: ct } as CryptoJS.lib.CipherParams, wordsFromBytes(enc), {
    iv, mode: CryptoJS.mode.CTR, padding: CryptoJS.pad.NoPadding
  })
  return bytesFromWords(p)
}

/** v1 旧格式解密（CBC+PKCS7，无前缀）——只读兼容历史分享，派生参数必须与历史实现一致 */
function encDecryptV1(cipherText: string, password: string, saltB64: string): Uint8Array {
  const i = cipherText.indexOf(':')
  if (i < 0) throw new Error('密文格式错误')
  const key = deriveKeyV1(password, saltB64)
  const iv = CryptoJS.enc.Base64.parse(cipherText.slice(0, i))
  const ct = CryptoJS.enc.Base64.parse(cipherText.slice(i + 1))
  // AES.decrypt 直接返回明文 WordArray（已去填充），不是 CipherParams 对象
  const p = CryptoJS.AES.decrypt({ ciphertext: ct } as CryptoJS.lib.CipherParams, key, {
    iv, mode: CryptoJS.mode.CBC, padding: CryptoJS.pad.Pkcs7
  })
  return bytesFromWords(p)
}

/** 解密切文：v2 前缀走 CTR+HMAC（带完整性校验），其余按 v1 旧格式（CBC）兼容解密 */
export function encDecryptBytes(cipherText: string, password: string, saltB64: string): Uint8Array {
  if (cipherText.startsWith(V2_PREFIX)) return encDecryptV2(cipherText, password, saltB64)
  return encDecryptV1(cipherText, password, saltB64)
}

/** 文本解密（UTF-8） */
export function encDecryptText(cipherText: string, password: string, saltB64: string): string {
  return new TextDecoder('utf-8').decode(encDecryptBytes(cipherText, password, saltB64))
}

/** 解密为 Blob（保留 MIME 以便 <img>/媒体播放） */
export function encDecryptBlob(cipherText: string, password: string, saltB64: string, mime = 'application/octet-stream'): Blob {
  return new Blob([encDecryptBytes(cipherText, password, saltB64)], { type: mime })
}