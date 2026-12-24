<template>
  <!-- 上传选项对话框：显式上传入口（工具栏/右键/共享盘）在排队前让用户临时选同名策略。
       拖拽 drop 与相册备份不经过这里，直接用全局默认。原生 <dialog>（焦点陷阱/Esc/遮罩）同 DialogHost -->
  <dialog class="uod-mask" ref="dlgEl" aria-label="上传选项" @close="onNativeClose" @click="onBackdrop">
    <div class="dlg-host">
      <div class="dlg-title">上传选项</div>
      <div class="dlg-msg">
        上传 {{ count }} 个文件到 <b>{{ path || '/' }}</b><template v-if="shared">（共享盘）</template>
      </div>
      <div class="uod-row">
        <label class="uod-label">服务器已有同名文件时</label>
        <select class="input" v-model="strategy">
          <option v-for="opt in CONFLICT_OPTIONS" :key="opt.value" :value="opt.value">{{ opt.label }}</option>
        </select>
        <div class="uod-hint">{{ HINTS[strategy] }}</div>
      </div>
      <div class="dlg-btns">
        <button class="btn" @click="dlgEl?.close()">取消</button>
        <button class="btn primary" @click="pick(strategy)">开始上传</button>
      </div>
    </div>
  </dialog>
</template>

<script setup lang="ts">
import { ref, onMounted } from 'vue'
import { CONFLICT_OPTIONS, type ConflictStrategy } from '../stores/transfer'

const props = defineProps<{
  count: number
  path: string
  shared?: boolean
  /** 初值 = 全局设置里的同名策略；用户可临时改 */
  defaultStrategy?: ConflictStrategy
}>()
const emit = defineEmits<{ confirm: [ConflictStrategy]; cancel: [] }>()

const HINTS: Record<ConflictStrategy, string> = {
  skip: '大小一致视为已传完整，直接跳过不重复传输；大小不同仍会覆盖',
  overwrite: '替换旧文件（旧版自动归档到版本历史，可找回）',
  rename: '自动加 (1) 后缀另存，不动旧文件'
}

const strategy = ref<ConflictStrategy>(props.defaultStrategy || 'skip')
const dlgEl = ref<HTMLDialogElement | null>(null)
let picked = false // 按钮落定标记：close 事件里区分「确定」与「取消/Esc/遮罩」

onMounted(() => { try { dlgEl.value?.showModal() } catch { /* 重复 open 抛错忽略 */ } })
function pick(s: ConflictStrategy) { picked = true; dlgEl.value?.close(); emit('confirm', s) }
function onNativeClose() { if (!picked) emit('cancel') }
function onBackdrop(e: MouseEvent) { if (e.target === dlgEl.value) dlgEl.value?.close() }
</script>

<style scoped>
.uod-mask {
  position: fixed; inset: 0; margin: 0; width: 100vw; height: 100vh;
  max-width: 100vw; max-height: 100vh; padding: 0; border: 0; background: transparent;
  display: grid; place-items: center;
}
.uod-mask::backdrop { background: rgba(0,0,0,0.28); }
.dlg-host {
  width: 420px; max-width: 90vw; border-radius: var(--radius-2xl); padding: 22px 24px;
  background: var(--bg50); backdrop-filter: blur(48px) saturate(2);
  border: 1px solid var(--stroke); box-shadow: var(--shadow);
  animation: rise 0.16s ease;
}
.dlg-title { font-size: 15px; font-weight: 600; margin-bottom: 8px; }
.dlg-msg { font-size: 13px; color: var(--text-2); line-height: 1.6; margin-bottom: 14px; }
.uod-row { display: flex; flex-direction: column; gap: 7px; }
.uod-label { font-size: 12.5px; color: var(--text-2); }
.uod-row .input { width: 100%; }
.uod-hint { font-size: 11.5px; color: var(--text-3); line-height: 1.55; }
.dlg-btns { display: flex; justify-content: flex-end; gap: 8px; margin-top: 18px; }
</style>