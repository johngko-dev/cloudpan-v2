// 口令登录的两步验证补层：三个主题登录页、锁屏和独立应用登录共用。
// 服务端口令通过后若账号启用了 TOTP 或邮箱验证码二次认证，返回 {needTotp:true} / {needEmailCode:true}（无 token）；
// 这里弹码输入重发，直到通过或被取消。所有登录入口必须走这里，避免绕过二次认证。
import { authApi, type LoginResult } from '../api/modules'
import { useUiDialog } from '../stores/dialog'

export async function loginWithSecondFactor(username: string, password: string): Promise<LoginResult> {
  let res = await authApi.login(username, password)
  while (res.needTotp || res.needEmailCode) {
    const isEmail = !!res.needEmailCode
    let tip = isEmail
      ? `该账号已开启邮箱验证码二次认证：验证码已发送至 ${res.maskedEmail || '绑定邮箱'}，请输入 6 位验证码`
      : '该账号已开启两步验证：请输入 6 位验证码（或一次性恢复码）'
    for (;;) {
      const input = await useUiDialog().prompt(tip, '', '验证并登录')
      if (input === null) throw new Error('已取消两步验证，未登录')
      const code = input.trim()
      if (!code) continue
      try {
        res = await authApi.login(username, password, isEmail ? { emailCode: code } : { totp: code })
        break
      } catch (e: any) {
        // 服务端对错误码与错误口令返回同形响应（防枚举），此处按码验证失败重试即可
        tip = isEmail
          ? `邮箱验证码错误或已失效（${e?.message || '请检查后重试'}）。可重新输入；若未收到邮件，请等待 60 秒冷却后重新登录触发发送`
          : '验证失败，请重新输入验证码或恢复码'
      }
    }
  }
  return res
}