#!/usr/bin/env node
// 构建前三方对账（任何一项漂移即构建失败）：
// ① APPS（stores/apps.ts）每个应用 id 必须在 themes/registry.ts 的 APP_LOADERS 有加载器，
//    否则该应用窗口会静默回落成记事本（appComponent 的 notepad 兜底）——photopea 曾
//    因删除 birdpaper 时被连带误删而触发此事故（2026-09-19）。
// ② router.go 挂的 AppGate/AppGateAny key 必须在 server/internal/apps/manifest.go 清单内，
//    否则 AppEnabled 对未知 key 默认放行 → 门控永远关不掉、应用中心也不显示
//    （2026-12-22 发现 clip/ocr/preview/push/totp/webhook 六键漂移，已补录）。
// ③ 前端 apps.ts 的 feature key 必须在 manifest 清单内（应用中心开关与前端入口一致）。
import { readFileSync } from 'node:fs'

const root = new URL('..', import.meta.url).pathname
const apps = readFileSync(root + 'src/stores/apps.ts', 'utf8')
const registry = readFileSync(root + 'src/themes/registry.ts', 'utf8')
const manifest = readFileSync(root + '../server/internal/apps/manifest.go', 'utf8')
const router = readFileSync(root + '../server/internal/handler/router.go', 'utf8')

// ① APPS ↔ APP_LOADERS
const ids = [...apps.matchAll(/id: '([a-z_]+)'/g)].map(m => m[1])
const section = registry.slice(registry.indexOf('APP_LOADERS'))
const loaders = [...section.matchAll(/^  ([a-z_]+): (?:\(\) => import|webappLoader)/gm)].map(m => m[1])
const missing = ids.filter(id => !loaders.includes(id))
if (missing.length) {
  console.error(`[check-app-registry] ① 以下应用缺少注册表加载器（会回落成记事本）：${missing.join(', ')}`)
  process.exit(1)
}

// ② AppGate key ⊆ manifest
const manifestKeys = new Set([...manifest.matchAll(/Key: "([a-z_]+)"/g)].map(m => m[1]))
const gateKeys = new Set()
for (const m of router.matchAll(/AppGate\("([a-z_]+)"\)/g)) gateKeys.add(m[1])
for (const m of router.matchAll(/AppGateAny\(([^)]+)\)/g)) {
  for (const k of m[1].matchAll(/"([a-z_]+)"/g)) gateKeys.add(k[1])
}
const orphanGates = [...gateKeys].filter(k => !manifestKeys.has(k))
if (orphanGates.length) {
  console.error(`[check-app-registry] ② 以下 AppGate key 不在 manifest（门控永远放行、应用中心不可关）：${orphanGates.join(', ')}`)
  process.exit(1)
}

// ③ 前端 feature key ⊆ manifest
const featureKeys = [...new Set([...apps.matchAll(/feature: '([a-z_]+)'/g)].map(m => m[1]))]
const orphanFeatures = featureKeys.filter(k => !manifestKeys.has(k))
if (orphanFeatures.length) {
  console.error(`[check-app-registry] ③ 以下前端 feature key 不在 manifest：${orphanFeatures.join(', ')}`)
  process.exit(1)
}

console.log(`[check-app-registry] OK: ${ids.length} 应用有加载器；${gateKeys.size} 个门控键、${featureKeys.length} 个 feature 键均在 manifest（共 ${manifestKeys.size} 项）`)