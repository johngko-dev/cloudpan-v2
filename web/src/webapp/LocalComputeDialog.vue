<template>
  <div v-if="d && d.open" class="lc-mask" @click.self="skip">
    <div class="lc-dialog" role="dialog" aria-modal="true" aria-label="连接本机渲染助手">
      <div class="lc-head">
        <div class="lc-logo">⚡</div>
        <div>
          <div class="lc-title">连接本机渲染助手</div>
          <div class="lc-sub">{{ d.reason || '用你本机的 CPU / GPU 渲染视频与音频，素材不上传项目服务器排队' }}</div>
        </div>
        <button class="lc-x" title="关闭" @click="skip">×</button>
      </div>

      <div class="lc-body">
        <div v-if="d.loading && !d.status" class="lc-state">
          <div class="lc-spinner"></div>
          <div>正在检测本机是否运行 CloudPan 渲染助手…</div>
        </div>

        <template v-else-if="d.status && !d.status.installed">
          <div class="lc-badge warn">{{ permissionBlocked ? '浏览器尚未允许访问本机设备' : '未检测到本机渲染助手' }}</div>
          <div v-if="permissionBlocked" class="lc-perm" data-testid="lc-permission">
            <template v-if="d.status.permission === 'denied'">
              浏览器已拒绝本站点访问<b>本机应用与服务（127.0.0.1）</b>。请点击地址栏左侧的锁 / 设置图标，把
              <b>「此设备上的应用 / Apps on device」</b>（部分版本显示为「本地网络 / Local network」）设为<b>允许</b>，
              然后点下方「重新检测」。
            </template>
            <template v-else>
              新版 Chrome / Edge 首次连接本机助手时，需要你允许本站点访问<b>本机应用与服务（127.0.0.1）</b>。
              请点击下方「允许访问本机设备并重新检测」，在浏览器弹窗里选择<b>允许</b>；如果已经安装助手仍提示未授权，
              请到地址栏左侧的站点设置中把 <b>「此设备上的应用 / Apps on device」</b> 设为允许。
            </template>
          </div>
          <p class="lc-p">
            本机渲染助手是一个独立的 Windows 小工具，只监听 <code>127.0.0.1</code> 回环地址，不会开放到局域网或公网。
            安装后，云幕剪辑等插件会优先用你本机的硬件和随包附带的 FFmpeg 渲染，导出更快、不占用项目服务器资源。
          </p>
          <ol class="lc-steps">
            <li>
              <a class="lc-download" :href="downloadUrl" :download="downloadName">⬇ 下载 Windows 安装包（{{ downloadSize }}）</a>
              <span class="lc-hint">支持 Windows 10 / 11 64 位</span>
            </li>
            <li>双击运行安装程序，按向导完成安装（无需管理员权限；安装完成会自动打开助手控制台）。若 Windows 弹出“已保护你的电脑”提示，点「更多信息 → 仍要运行」。</li>
            <li>回到这里点「我已安装，重新检测」，再输入助手控制台显示的 6 位配对码。</li>
          </ol>
          <div class="lc-note">
            未安装也不影响使用：关闭本窗口后，云幕剪辑会自动使用「浏览器/云端」方式继续导出。
          </div>
        </template>

        <template v-else-if="d.status && d.status.installed && !d.status.paired">
          <div class="lc-badge">
            已检测到本机助手 <b>{{ d.status.helperName }}</b> v{{ d.status.helperVersion }} · 端口 {{ d.status.port }}
          </div>
          <div class="lc-pair">
            <div class="lc-pair-step">
              <span class="lc-num">1</span>
              <div>
                打开助手控制台查看当前 6 位配对码：
                <a class="lc-link" :href="consoleUrl" target="_blank" rel="noopener noreferrer">打开本机助手控制台 ↗</a>
                <div class="lc-hint">也可以双击任务栏右下角的托盘图标，或开始菜单里的「CloudPan 本机渲染助手」。</div>
              </div>
            </div>
            <div class="lc-pair-step">
              <span class="lc-num">2</span>
              <div class="lc-code-box">
                <input
                  v-model="code"
                  class="lc-code-input"
                  inputmode="numeric"
                  maxlength="6"
                  placeholder="输入 6 位配对码"
                  autocomplete="one-time-code"
                  @keyup.enter="confirm"
                />
                <button class="lc-btn primary" :disabled="d.pairing || code.trim().length !== 6" @click="confirm">
                  {{ d.pairing ? '配对中…' : '确认配对' }}
                </button>
              </div>
              <div class="lc-hint">
                <template v-if="remain > 0">配对码有效期还剩 {{ remain }} 秒；</template>
                <template v-else>配对码已过期，请点击刷新；</template>
                <a class="lc-link" href="#" @click.prevent="regen">刷新配对码</a>
              </div>
            </div>
          </div>
        </template>

        <template v-else-if="d.status && d.status.paired">
          <div class="lc-badge ok">✓ 本机渲染助手已连接</div>
          <div class="lc-caps">
            <div><span>助手版本</span><b>{{ d.status.helperName }} v{{ d.status.helperVersion }}</b></div>
            <div><span>本机端口</span><b>127.0.0.1:{{ d.status.port }}</b></div>
            <div><span>FFmpeg</span><b>{{ d.status.capabilities?.ffmpeg ? (d.status.capabilities?.ffmpegVersion || '可用') : '不可用' }}</b></div>
            <div>
              <span>硬件加速</span>
              <b>
                {{ d.status.capabilities?.hardwareAccelerated ? '可用' : '仅 CPU 软件编码' }}
                <template v-if="d.status.capabilities?.gpu"> · {{ d.status.capabilities.gpu }}</template>
              </b>
            </div>
            <div>
              <span>首选视频编码</span>
              <b>{{ videoEncoderLabel }}</b>
            </div>
          </div>
          <div class="lc-note">
            之后云幕剪辑导出时会优先把素材直接送到本机助手渲染，媒体只在本机浏览器与 127.0.0.1 之间传输。
          </div>
        </template>

        <div v-if="d.error" class="lc-error">{{ d.error }}</div>
      </div>

      <div class="lc-foot">
        <template v-if="d.status?.installed && d.status?.paired">
          <button class="lc-btn ghost" :disabled="d.loading" @click="unpair">解除本站点配对</button>
          <button class="lc-btn primary" @click="finish">完成</button>
        </template>
        <template v-else>
          <button class="lc-btn ghost" @click="skip">暂不连接，使用云端渲染</button>
          <button v-if="d.status && !d.status.installed" class="lc-btn primary" :disabled="d.loading" @click="refresh">
            {{ d.loading ? '检测中…' : (permissionBlocked ? '允许访问本机设备并重新检测' : '我已安装，重新检测') }}
          </button>
          <button v-else-if="d.status" class="lc-btn" :disabled="d.loading" @click="refresh">重新检测</button>
        </template>
      </div>
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed, onBeforeUnmount, ref, watch } from 'vue'
import {
  closeLocalDialog,
  confirmLocalDialogPairing,
  HELPER_DOWNLOAD_NAME,
  HELPER_DOWNLOAD_SIZE,
  HELPER_DOWNLOAD_URL,
  lcDialog,
  refreshLocalDialog,
  startLocalDialogPairing,
  unpairLocalHelper
} from './localCompute'

const d = lcDialog
const code = ref('')
const now = ref(Date.now())
const downloadUrl = HELPER_DOWNLOAD_URL
const downloadName = HELPER_DOWNLOAD_NAME
const downloadSize = HELPER_DOWNLOAD_SIZE
let timer: number | null = null

const consoleUrl = computed(() => d.value?.status?.port ? `http://127.0.0.1:${d.value.status.port}/` : '#')
const permissionBlocked = computed(() => {
  // 仅浏览器明确拒绝时提示权限；'prompt' 在首次访问且尚未安装助手时也会出现，
  // 此时应正常展示“下载 Windows 安装包”，由用户点击检测按钮触发浏览器授权弹窗。
  return d.value?.status?.permission === 'denied'
})
const remain = computed(() => {
  if (!d.value?.pairExpiresAt) return 0
  return Math.max(0, Math.ceil((d.value.pairExpiresAt - now.value) / 1000))
})
const videoEncoderLabel = computed(() => {
  const caps = d.value?.status?.capabilities
  const pref = caps?.preferredVideo
  if (!pref) return 'CPU x264'
  const enc = caps?.videoEncoders?.find(e => e.id === pref)
  return enc ? `${enc.name}${enc.hardware ? '（GPU 硬件加速）' : '（CPU 软件编码）'}` : pref
})

watch(() => d.value?.open, (open) => {
  code.value = ''
  if (open) {
    now.value = Date.now()
    if (timer == null) timer = window.setInterval(() => { now.value = Date.now() }, 1000)
  } else if (timer != null) {
    window.clearInterval(timer)
    timer = null
  }
})
onBeforeUnmount(() => { if (timer != null) window.clearInterval(timer) })

function refresh() {
  void refreshLocalDialog()
}
function regen() {
  d.value && (d.value.pairId = '')
  void startLocalDialogPairing()
}
async function confirm() {
  if (!d.value || d.value.pairing) return
  const ok = await confirmLocalDialogPairing(code.value)
  if (ok) code.value = ''
}
async function unpair() {
  if (!d.value) return
  d.value.purging = true; d.value.error = ''
  try {
    await unpairLocalHelper()
    await refreshLocalDialog()
  } catch (e: any) {
    d.value.error = e?.message || '解除配对失败'
  } finally {
    if (d.value) d.value.purging = false
  }
}
function finish() {
  closeLocalDialog(true)
}
function skip() {
  closeLocalDialog(false)
}
</script>

<style scoped>
.lc-mask {
  position: fixed; inset: 0; z-index: 6000;
  background: rgba(5, 9, 18, 0.62); backdrop-filter: blur(3px);
  display: flex; align-items: center; justify-content: center; padding: 20px;
}
.lc-dialog {
  width: min(540px, 100%); max-height: min(86vh, 720px); overflow: auto;
  background: #141c2b; color: #e6edf7;
  border: 1px solid rgba(120, 170, 255, 0.22); border-radius: 16px;
  box-shadow: 0 24px 70px rgba(0, 0, 0, 0.55);
  font-size: 14px; line-height: 1.6;
}
.lc-head { display: flex; align-items: center; gap: 12px; padding: 18px 20px 14px; border-bottom: 1px solid rgba(255,255,255,0.07); }
.lc-logo {
  width: 38px; height: 38px; border-radius: 10px; flex: none;
  display: flex; align-items: center; justify-content: center;
  background: linear-gradient(135deg, #2f7bff, #6f4bff); font-size: 20px;
}
.lc-title { font-size: 17px; font-weight: 600; }
.lc-sub { font-size: 12px; color: #93a4bf; margin-top: 2px; }
.lc-x { margin-left: auto; align-self: flex-start; background: none; border: none; color: #8b9bb4; font-size: 22px; cursor: pointer; line-height: 1; }
.lc-x:hover { color: #fff; }
.lc-body { padding: 16px 20px 6px; }
.lc-state { display: flex; align-items: center; gap: 10px; color: #a9b8cf; padding: 22px 0; }
.lc-spinner { width: 18px; height: 18px; border: 2px solid rgba(120,170,255,.25); border-top-color: #5b9cff; border-radius: 50%; animation: lcspin .8s linear infinite; }
@keyframes lcspin { to { transform: rotate(360deg); } }
.lc-badge { display: inline-block; padding: 5px 10px; border-radius: 8px; background: rgba(80, 140, 255, 0.14); color: #b8d4ff; font-size: 12.5px; margin-bottom: 10px; }
.lc-badge.warn { background: rgba(255, 176, 64, 0.14); color: #ffd08a; }
.lc-badge.ok { background: rgba(52, 199, 130, 0.16); color: #7ce6b4; }
.lc-p { margin: 0 0 12px; color: #b9c6da; }
.lc-p code { background: rgba(255,255,255,0.08); padding: 1px 5px; border-radius: 4px; }
.lc-steps { margin: 0 0 12px; padding-left: 20px; color: #b9c6da; }
.lc-steps li { margin-bottom: 10px; }
.lc-download {
  display: inline-block; background: linear-gradient(135deg, #2f7bff, #5c63ff); color: #fff; text-decoration: none;
  padding: 7px 14px; border-radius: 9px; font-weight: 600; margin-right: 8px;
}
.lc-download:hover { filter: brightness(1.08); }
.lc-hint { font-size: 12px; color: #8193ad; margin-top: 4px; }
.lc-note { background: rgba(255,255,255,0.04); border-radius: 9px; padding: 9px 12px; color: #93a4bf; font-size: 12.5px; margin: 10px 0 8px; }
.lc-pair-step { display: flex; gap: 10px; margin-bottom: 14px; }
.lc-num { flex: none; width: 22px; height: 22px; border-radius: 50%; background: #2f7bff; color: #fff; font-size: 12px; display: flex; align-items: center; justify-content: center; margin-top: 1px; }
.lc-link { color: #7fb2ff; text-decoration: none; }
.lc-link:hover { text-decoration: underline; }
.lc-code-box { display: flex; gap: 8px; margin: 8px 0 4px; }
.lc-code-input {
  flex: 1; min-width: 0; background: #0c1320; border: 1px solid rgba(120,170,255,.35); color: #fff;
  border-radius: 9px; padding: 9px 12px; font-size: 20px; letter-spacing: 6px; outline: none;
}
.lc-code-input:focus { border-color: #5b9cff; box-shadow: 0 0 0 3px rgba(70,130,255,.18); }
.lc-caps { background: rgba(255,255,255,0.035); border-radius: 10px; padding: 8px 12px; margin-bottom: 8px; }
.lc-caps > div { display: flex; gap: 12px; padding: 5px 0; border-bottom: 1px dashed rgba(255,255,255,0.06); font-size: 13px; }
.lc-caps > div:last-child { border-bottom: none; }
.lc-caps span { width: 96px; flex: none; color: #8497b2; }
.lc-caps b { font-weight: 500; color: #dce7f7; word-break: break-all; }
.lc-perm { background: rgba(255, 176, 64, 0.12); border: 1px solid rgba(255, 176, 64, 0.28); color: #ffd9a3; border-radius: 9px; padding: 9px 12px; margin: 0 0 12px; font-size: 12.5px; line-height: 1.65; }
.lc-perm b { color: #fff1d6; font-weight: 600; }
.lc-error { background: rgba(255, 80, 80, .14); color: #ff9e9e; border-radius: 8px; padding: 8px 11px; margin: 8px 0; font-size: 13px; }
.lc-foot { display: flex; justify-content: flex-end; gap: 8px; padding: 14px 20px 18px; flex-wrap: wrap; }
.lc-btn {
  border: 1px solid rgba(140, 170, 220, .3); background: rgba(255,255,255,0.05); color: #dce7f7;
  border-radius: 9px; padding: 8px 14px; font-size: 13px; cursor: pointer;
}
.lc-btn:hover:not(:disabled) { background: rgba(255,255,255,0.1); }
.lc-btn:disabled { opacity: .5; cursor: not-allowed; }
.lc-btn.primary { background: linear-gradient(135deg, #2f7bff, #5c63ff); border-color: transparent; color: #fff; font-weight: 600; }
.lc-btn.ghost { border-color: transparent; background: transparent; color: #90a3bf; }
</style>