import { describe, expect, it } from 'vitest'
import { notificationTarget } from './notificationTarget'

describe('notificationTarget', () => {
  it('任务通知跳转到任务中心并保留任务 ID', () => {
    expect(notificationTarget({ type: 'task', refId: 42 })).toMatchObject({
      app: 'tasks', props: { focusTaskId: 42 }, label: '查看任务'
    })
  })

  it('无任务 ID 的收集通知仍可打开任务中心', () => {
    expect(notificationTarget({ type: 'task', refId: 0 })?.props).toEqual({})
  })

  it('配额通知跳转到账号与存储设置', () => {
    expect(notificationTarget({ type: 'quota', refId: 0 })).toMatchObject({
      app: 'settings', props: { tab: 'account' }, label: '查看用量'
    })
  })

  it('普通通知不制造无效跳转', () => {
    expect(notificationTarget({ type: 'system', refId: 9 })).toBeNull()
  })

  it('任务中心不可用时任务通知降级为仅已读，不生成深链', () => {
    expect(notificationTarget({ type: 'task', refId: 42 }, { tasksAvailable: false })).toBeNull()
  })
})
