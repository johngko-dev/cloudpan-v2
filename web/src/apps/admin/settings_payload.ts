export const SECRET_SETTING_KEYS = ['notify_webhook_token', 'notify_email_pass', 'update_proxy'] as const

/**
 * 构造站点设置 PUT payload：
 * - 非敏感项按当前编辑值提交；
 * - 敏感项只写不回显：用户输入新值才提交；留空表示保持原值（不下发该键）；点“清除”才下发空串。
 */
export function buildSettingsPayload(
  values: Record<string, string>,
  secretClear: Record<string, boolean>,
): Record<string, string> {
  const payload: Record<string, string> = {}
  for (const [k, v] of Object.entries(values)) payload[k] = v == null ? '' : String(v)
  for (const k of SECRET_SETTING_KEYS) {
    const raw = (values[k] || '').trim()
    if (secretClear[k]) payload[k] = ''
    else if (raw) payload[k] = raw
    else delete payload[k]
  }
  return payload
}
