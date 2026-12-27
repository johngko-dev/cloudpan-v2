<template>
  <div v-if="showDialog && jobs.length" class="fops-mask" @click.self="showDialog = false">
    <div class="fops-dlg" role="dialog" aria-label="文件操作进度">
      <div class="fops-head">
        <b>文件操作</b>
        <span class="fops-sub" v-if="activeCount">正在进行 {{ activeCount }} 项</span>
        <span style="flex: 1"></span>
        <button class="fops-min" title="最小化（可在任务栏重新打开）" @click="showDialog = false">—</button>
      </div>
      <div class="fops-list">
        <div v-for="j in jobs" :key="j.id" class="fops-item" :class="j.status">
          <div class="fops-row">
            <span class="fops-title">
              {{ j.status === 'done' ? '已完成' : j.status === 'error' ? '失败' : j.status === 'cancelled' ? '已取消' : (j.op === 'move' ? '正在剪切' : '正在复制') }}
              · {{ j.itemCount }} 个项目
            </span>
            <span class="fops-pct">{{ Math.round(j.percent) }}%</span>
            <button v-if="j.status === 'queued' || j.status === 'running'" class="fops-btn" @click="cancel(j.id)">取消</button>
            <button v-else class="fops-btn" @click="dismiss(j.id)">关闭</button>
          </div>
          <div class="fops-path" :title="j.currentPath">{{ j.sources?.[0]?.policyName }}:{{ j.sources?.[0]?.path }} → {{ j.dstPolicyName }}:{{ j.dstDir }}</div>
          <div class="fops-bar"><div class="fops-fill" :style="{ width: Math.max(0, Math.min(100, j.percent)) + '%' }"></div></div>
          <div class="fops-meta">
            <span v-if="j.status === 'running' && j.phase === 'deleting'">正在移除源文件与目录…</span>
            <span v-else-if="j.currentPath">{{ j.currentPath }}</span>
            <span v-if="j.status === 'running'">{{ fmtSize(j.doneBytes) }} / {{ fmtSize(j.totalBytes) }} · {{ fmtSize(j.speed) }}/s</span>
            <span v-if="j.status === 'done'">{{ fmtSize(j.totalBytes) }} · {{ j.totalFiles }} 个文件</span>
            <span v-if="j.status === 'error'" class="fops-err">{{ j.error }}</span>
          </div>
        </div>
      </div>
      <div class="fops-foot">
        <button v-if="jobs.some(j => !(j.status === 'queued' || j.status === 'running'))" class="fops-btn" @click="clearFinished">清除已完成</button>
        <span style="flex: 1"></span>
        <button class="fops-btn" @click="showDialog = false">后台运行</button>
      </div>
    </div>
  </div>
</template>
<script setup lang="ts">
import { useFileOps } from '../stores/fileOps'
const { jobs, showDialog, activeCount, cancel, dismiss, clearFinished } = useFileOps()
function fmtSize(n: number) {
  if (!n || n < 0) return '0 B'
  if (n < 1024) return n + ' B'
  if (n < 1024 * 1024) return (n / 1024).toFixed(1) + ' KB'
  if (n < 1024 * 1024 * 1024) return (n / 1024 / 1024).toFixed(1) + ' MB'
  return (n / 1024 / 1024 / 1024).toFixed(2) + ' GB'
}
</script>
<style scoped>
.fops-mask { position: fixed; inset: 0; z-index: 9998; display: flex; align-items: flex-end; justify-content: flex-end; pointer-events: none; }
.fops-dlg { pointer-events: auto; width: min(460px, calc(100vw - 24px)); max-height: 70vh; margin: 16px; background: var(--bg-2, #202124); color: var(--text-1, #eee); border: 1px solid var(--border, #444); border-radius: 10px; box-shadow: 0 12px 40px rgba(0,0,0,.45); display: flex; flex-direction: column; overflow: hidden; }
.fops-head { display: flex; align-items: center; gap: 8px; padding: 10px 12px; border-bottom: 1px solid var(--border, #3a3a3a); }
.fops-sub { font-size: 12px; color: var(--text-3, #999); }
.fops-min { border: 0; background: transparent; color: var(--text-2, #ccc); cursor: pointer; font-size: 16px; }
.fops-list { overflow: auto; padding: 6px 12px; }
.fops-item { padding: 9px 0; border-bottom: 1px solid var(--border, #333); }
.fops-item:last-child { border-bottom: 0; }
.fops-row { display: flex; align-items: center; gap: 8px; }
.fops-title { font-weight: 600; font-size: 13px; }
.fops-pct { margin-left: auto; font-size: 12px; font-variant-numeric: tabular-nums; }
.fops-btn { border: 1px solid var(--border, #555); background: transparent; color: inherit; border-radius: 5px; padding: 2px 8px; font-size: 12px; cursor: pointer; }
.fops-path { font-size: 11.5px; color: var(--text-3, #999); overflow: hidden; text-overflow: ellipsis; white-space: nowrap; margin-top: 3px; }
.fops-bar { height: 6px; background: rgba(127,127,127,.25); border-radius: 4px; overflow: hidden; margin: 6px 0 4px; }
.fops-fill { height: 100%; background: var(--accent, #4c8dff); transition: width .25s ease; }
.fops-item.done .fops-fill { background: #38a169; }
.fops-item.error .fops-fill { background: #e53e3e; }
.fops-meta { display: flex; align-items: center; gap: 8px; font-size: 11.5px; color: var(--text-3, #999); min-height: 16px; }
.fops-meta > span:first-child { flex: 1; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.fops-err { color: #ff7875; white-space: normal; }
.fops-foot { display: flex; padding: 8px 12px; border-top: 1px solid var(--border, #3a3a3a); }
</style>
