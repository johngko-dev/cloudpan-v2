<template>
  <div v-if="showBanner" class="cp-install-banner" role="region" aria-label="安装 CloudPan 桌面应用">
    <span class="cp-install-ico">⬇</span>
    <div class="cp-install-text">
      <b>把 CloudPan 安装到 Windows 桌面</b>
      <span>桌面图标一键启动，静态界面缓存到本机，打开更快；配合本机增强组件还能使用本机硬件加速。</span>
    </div>
    <div class="cp-install-actions">
      <button class="primary" @click="onInstall">{{ canPrompt ? '安装到桌面' : '查看安装方法' }}</button>
      <button class="ghost" @click="dismiss">暂不</button>
    </div>
  </div>

  <div v-if="guideOpen" class="cp-install-mask" @click.self="guideOpen = false">
    <section class="cp-install-dialog" role="dialog" aria-modal="true" aria-label="安装到 Windows 桌面">
      <button class="cp-install-x" @click="guideOpen = false">×</button>
      <h3>安装 CloudPan 桌面应用</h3>
      <ol>
        <li>使用 <b>Microsoft Edge</b> 或 <b>Google Chrome</b> 打开本站（Windows 10 / 11）。</li>
        <li>点击浏览器地址栏右侧的<b>「安装应用」/ 显示器带箭头图标</b>；或打开浏览器菜单 →「应用 / 保存并分享」→「将此站点作为应用安装」。</li>
        <li>安装完成后，Windows 开始菜单和桌面会出现 <b>CloudPan</b> 图标；以后双击图标即可独立窗口启动，不再依赖浏览器标签页。</li>
        <li>应用会把界面静态资源缓存在本机；文件数据仍实时从你的 CloudPan 服务器读取。</li>
      </ol>
      <div class="cp-install-helper">
        <div>
          <b>本机增强组件（可选）</b>
          <span>用于视频/音频渲染、图片批处理等本地硬件能力，只监听本机回环地址。</span>
        </div>
        <button class="primary" @click="openHelper">检测 / 安装本机增强组件</button>
      </div>
      <div class="cp-install-foot">
        <span v-if="installed">已在独立应用模式运行</span>
        <button class="ghost" @click="guideOpen = false">知道了</button>
      </div>
    </section>
  </div>
</template>

<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import {
  dismissInstallPrompt, initInstallPrompt, installPromptState, promptInstall
} from '../utils/installPrompt'
import { connectLocalCompute } from '../webapp/localCompute'

const guideOpen = ref(false)
const canPrompt = installPromptState.canPrompt
const installed = installPromptState.installed
const dismissed = installPromptState.dismissed
const showBanner = computed(() => !installed.value && !dismissed.value)

onMounted(() => { initInstallPrompt() })

async function onInstall() {
  if (canPrompt.value) {
    const res = await promptInstall()
    if (res === 'accepted' || res === 'dismissed') return
  }
  guideOpen.value = true
}
function dismiss() { dismissInstallPrompt() }
function openHelper() {
  guideOpen.value = false
  void connectLocalCompute('启用本机增强组件，让插件优先使用本机 CPU / GPU')
}
</script>

<style scoped>
.cp-install-banner {
  position: fixed; right: 18px; bottom: 86px; z-index: 9500;
  display: flex; align-items: center; gap: 12px; max-width: min(620px, calc(100vw - 36px));
  padding: 12px 14px; border-radius: 16px;
  background: var(--card, #fff); color: var(--text, #172033);
  border: 1px solid var(--stroke, rgba(120,130,160,.22));
  box-shadow: 0 14px 40px rgba(15, 24, 48, .22);
}
.cp-install-ico { width: 36px; height: 36px; flex: none; border-radius: 11px; display: grid; place-items: center; background: rgba(36,115,220,.14); color: #2473dc; font-size: 18px; }
.cp-install-text { display: flex; flex-direction: column; gap: 3px; min-width: 0; }
.cp-install-text b { font-size: 13.5px; }
.cp-install-text span { font-size: 12px; line-height: 1.5; color: var(--text-3, #6d778d); }
.cp-install-actions { display: flex; gap: 7px; flex: none; }
.cp-install-actions button, .cp-install-foot button, .cp-install-helper button { height: 34px; padding: 0 13px; border-radius: 10px; border: 1px solid var(--stroke, rgba(120,130,160,.25)); background: transparent; color: inherit; font-size: 12.5px; font-weight: 600; cursor: pointer; }
button.primary { background: linear-gradient(135deg, #3b82f6, #2563eb); border-color: transparent; color: #fff; }
button.ghost { color: var(--text-3, #6d778d); }
.cp-install-mask { position: fixed; inset: 0; z-index: 9600; display: grid; place-items: center; background: rgba(8, 12, 28, .48); backdrop-filter: blur(6px); }
.cp-install-dialog { position: relative; width: min(520px, calc(100vw - 28px)); max-height: 86vh; overflow-y: auto; padding: 24px 22px 18px; border-radius: 20px; background: var(--card, #fff); color: var(--text, #172033); border: 1px solid var(--stroke, rgba(120,130,160,.22)); box-shadow: 0 26px 70px rgba(0,0,0,.34); }
.cp-install-x { position: absolute; right: 12px; top: 10px; width: 30px; height: 30px; border-radius: 50%; border: 0; background: rgba(120,130,160,.14); color: inherit; font-size: 19px; cursor: pointer; }
.cp-install-dialog h3 { margin: 0 0 14px; font-size: 18px; }
.cp-install-dialog ol { margin: 0; padding-left: 20px; display: flex; flex-direction: column; gap: 9px; font-size: 13px; line-height: 1.65; color: var(--text-2, #4c5870); }
.cp-install-helper { margin-top: 16px; padding: 12px; border-radius: 14px; background: rgba(36,115,220,.08); display: flex; align-items: center; justify-content: space-between; gap: 12px; }
.cp-install-helper div { display: flex; flex-direction: column; gap: 3px; }
.cp-install-helper b { font-size: 13px; }
.cp-install-helper span { font-size: 11.5px; line-height: 1.5; color: var(--text-3, #6d778d); }
.cp-install-foot { display: flex; align-items: center; justify-content: space-between; margin-top: 16px; font-size: 12px; color: var(--text-3, #6d778d); }
@media (max-width: 760px) {
  .cp-install-banner { display: none; }
}
</style>
