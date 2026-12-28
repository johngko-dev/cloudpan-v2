import { describe, it, expect } from 'vitest'
import { buildSettingsPayload } from './settings_payload'

describe('站点设置保存 payload', () => {
  it('普通设置原样提交，敏感项留空不下发（保留服务端原值）', () => {
    const p = buildSettingsPayload(
      { site_name: 'CloudPan', register_open: 'true', notify_webhook_token: '', notify_email_pass: '  ' },
      {},
    )
    expect(p).toEqual({ site_name: 'CloudPan', register_open: 'true' })
    expect('notify_webhook_token' in p).toBe(false)
    expect('notify_email_pass' in p).toBe(false)
  })

  it('update_proxy 同样按敏感项处理：留空不下发，输入才提交', () => {
    const keep = buildSettingsPayload({ update_proxy: '' }, {})
    expect('update_proxy' in keep).toBe(false)
    const set = buildSettingsPayload({ update_proxy: ' http://u:p@proxy.example.com ' }, {})
    expect(set.update_proxy).toBe('http://u:p@proxy.example.com')
    const clear = buildSettingsPayload({ update_proxy: '' }, { update_proxy: true })
    expect(clear.update_proxy).toBe('')
  })

  it('敏感项输入新值才提交，点清除提交空串', () => {
    const p = buildSettingsPayload(
      { site_name: 'X', notify_webhook_token: '  new-token ', notify_email_pass: 'pass' },
      { notify_email_pass: true },
    )
    expect(p.notify_webhook_token).toBe('new-token')
    expect(p.notify_email_pass).toBe('')
  })
})
