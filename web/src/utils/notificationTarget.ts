export interface NotificationLike {
  type: string
  refId: number
}

export interface NotificationTarget {
  app: 'tasks' | 'settings'
  props: Record<string, unknown>
  title: string
  icon: string
  label: string
}

/** 将通知的关联对象映射为桌面应用深链；无关联对象时只标记已读。 */
export function notificationTarget(n: NotificationLike): NotificationTarget | null {
  if (n.type === 'task') {
    return {
      app: 'tasks',
      props: n.refId > 0 ? { focusTaskId: n.refId } : {},
      title: '任务中心', icon: 'tasks', label: '查看任务'
    }
  }
  if (n.type === 'quota') {
    return {
      app: 'settings', props: { tab: 'account' },
      title: '账号与存储', icon: 'settings', label: '查看用量'
    }
  }
  return null
}
