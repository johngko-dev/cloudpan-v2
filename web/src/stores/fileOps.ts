import { ref, computed } from 'vue'
import { fsApi, type FsJob } from '../api/modules'

/** 全局文件复制/剪切任务：轮询进度、支持取消；完成时触发界面刷新。 */
const jobs = ref<FsJob[]>([])
const showDialog = ref(false)
const finishedTick = ref(0)
const activeCount = computed(() => jobs.value.filter(j => j.status === 'queued' || j.status === 'running').length)
const activeJobs = computed(() => jobs.value.filter(j => j.status === 'queued' || j.status === 'running'))
let timer: number | undefined
let polling = false

function upsert(j: FsJob) {
  const i = jobs.value.findIndex(x => x.id === j.id)
  const prev = i >= 0 ? jobs.value[i] : null
  if (i >= 0) jobs.value[i] = j
  else jobs.value.unshift(j)
  if (jobs.value.length > 30) jobs.value.splice(30)
  if (prev && (prev.status === 'queued' || prev.status === 'running') && (j.status === 'done' || j.status === 'error' || j.status === 'cancelled')) {
    finishedTick.value++
  }
}

function ensurePoll() {
  if (timer != null) return
  timer = window.setInterval(poll, 400)
}
function stopPollIfIdle() {
  if (!activeCount.value && timer != null) {
    window.clearInterval(timer); timer = undefined
  }
}
async function poll() {
  if (polling) return
  polling = true
  try {
    const active = jobs.value.filter(j => j.status === 'queued' || j.status === 'running')
    if (!active.length) { stopPollIfIdle(); return }
    await Promise.all(active.map(async j => {
      try { upsert(await fsApi.fsJob(j.id)) } catch { /* 网络抖动下一轮重试 */ }
    }))
    stopPollIfIdle()
  } finally { polling = false }
}

async function start(op: 'copy' | 'move', dstPolicyId: number, dstDir: string, items: { policyId: number; path: string }[], overwrite = false) {
  const j = await fsApi.createFsJob({ op, dstPolicyId, dstDir, items, overwrite })
  upsert(j)
  showDialog.value = true
  ensurePoll()
  return j
}
async function cancel(id: string) {
  try { upsert(await fsApi.cancelFsJob(id)) } catch { /* ignore */ }
}
function dismiss(id: string) {
  const j = jobs.value.find(x => x.id === id)
  if (j && (j.status === 'queued' || j.status === 'running')) return
  jobs.value = jobs.value.filter(x => x.id !== id)
}
function clearFinished() { jobs.value = jobs.value.filter(j => j.status === 'queued' || j.status === 'running') }

export function useFileOps() {
  return { jobs, showDialog, activeCount, activeJobs, finishedTick, start, cancel, dismiss, clearFinished }
}
