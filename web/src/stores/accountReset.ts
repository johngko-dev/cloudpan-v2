// 账号切换/登出时清理只属于上一登录会话的前端内存态。
// 后端已按 token / user_id 强制隔离，这里避免同一标签页直接换账号登录时把旧账号的
// 通知列表、已打开窗口（含管理台窗口）和权限快照短暂渲染给新账号。
import { useNotify } from './notify'
import { useWindows } from './windows'
import { useAppState } from './appstate'
import { useRecycle } from './recycle'

export function resetAccountScopedState() {
  useNotify().reset()
  useWindows().$reset()
  useAppState().$reset()
  useRecycle().reset()
}