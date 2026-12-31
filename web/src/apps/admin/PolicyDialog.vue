<template>
  <!-- 挂载 / 编辑存储（本地目录 / 各云盘 + 扫码授权） -->
  <div class="dialog-mask" v-if="policyShow" @click.self="closePolicy">
    <div class="dialog" style="width: 480px">
      <h3>{{ editPolicy.id ? '编辑' : '挂载' }}存储</h3>
      <div class="dialog-body" style="padding-right: 4px">
      <div class="row">
        <label>类型</label>
        <select class="input" v-model="editPolicy.type" style="width: 100%">
          <option value="local">本地磁盘目录</option>
          <option value="pan123">123云盘（官方开放平台）</option>
          <option value="aliyun">阿里云盘（公共授权 / 自建应用）</option>
          <option value="baidu">百度网盘（官方 API，默认只读）</option>
        </select>
      </div>
      <div class="row"><label>显示名称</label><input class="input" v-model="editPolicy.name" placeholder="如：我的阿里云盘" style="width: 100%" /></div>
      <div class="row"><label>虚拟盘符</label><input class="input" v-model="editPolicy.letter" @input="onPolicyLetterChange" placeholder="C / D / X / 阿里 ..." style="width: 100%" /></div>
      <div class="row" v-if="editPolicy.type === 'local'">
        <label>服务器上的物理目录（完整绝对路径）</label>
        <div style="display: flex; gap: 8px">
          <input class="input" v-model="editPolicy.rootPath" @input="policyPathTouched = true"
            :placeholder="storageInfo ? '例如 ' + storageInfo.defaultRoot : '正在读取当前程序的默认绝对路径…'" style="flex: 1; min-width: 0" />
          <button class="btn" type="button" title="复制完整绝对路径" @click="copyRootPath" :disabled="!editPolicy.rootPath">复制</button>
        </div>
        <div v-if="storageInfo" class="ac-guide" style="margin-top: 4px; line-height: 1.6">
          已自动抓取当前程序默认目录：<code>{{ storageInfo.defaultRoot }}</code><br />
          程序运行目录：<code>{{ storageInfo.programDir }}</code>；数据目录：<code>{{ storageInfo.dataDir }}</code><br />
          如不想放在默认目录，可直接把上方路径改成服务器上其他真实绝对目录（默认存储根：<code>{{ storageInfo.storageRoot }}</code>）。
          <button class="btn" type="button" style="padding: 2px 8px; margin-left: 6px" @click="resetPolicyRootToDefault">恢复默认路径</button>
        </div>
        <div v-else class="ac-guide" style="margin-top: 4px">正在自动读取程序当前运行目录与默认存储路径…</div>
        <div v-if="editPolicy.id" class="ac-guide" style="margin-top: 4px">已有数据的本地存储不能直接修改根目录；如需更换位置，请新建存储并迁移数据，避免原文件失联。</div>
      </div>
      <div class="row" v-if="editPolicy.type === 'local'">
        <label>分区大小（GB）</label>
        <input class="input" v-model.number="editPolicy.quotaGB" type="number" min="0" step="1"
          placeholder="留空 = 自动（根目录所在分区的真实大小）" style="width: 100%" />
        <div class="ac-guide" style="margin-top: 4px">管理员视角的分区总容量：留空取磁盘真实大小；填写则按此标称值显示「已用 / 总 / 剩余」（如整盘 5TB 中划 500GB 给此盘）</div>
      </div>
      <template v-if="editPolicy.type === 'pan123'">
        <div class="row"><label>ClientID（123 开放平台）</label><input class="input" v-model="pOpts.client_id" style="width: 100%" /></div>
        <div class="row"><label>ClientSecret</label><input class="input" v-model="pOpts.client_secret" :placeholder="secretPh('client_secret')" autocomplete="new-password" style="width: 100%" /></div>
      </template>
      <template v-else-if="editPolicy.type === 'aliyun'">
        <div class="row">
          <label>授权方式</label>
          <select class="input" :value="aliyunMode()" @change="pOpts.auth_mode = ($event.target as HTMLSelectElement).value" style="width: 100%">
            <option value="public">公共授权（推荐，无需申请开放平台应用）</option>
            <option value="direct">自建应用直连（仅已获批开发者）</option>
          </select>
        </div>
        <template v-if="aliyunMode() === 'public'">
          <div class="row">
            <label>refresh_token</label>
            <div style="display: flex; gap: 8px"><input class="input" v-model="pOpts.refresh_token" :placeholder="secretPh('refresh_token', '扫码授权后自动保存，也可手动粘贴')" autocomplete="off" style="flex: 1" /><button class="btn" @click="startAuth()">扫码授权</button></div>
          </div>
        </template>
        <template v-else>
          <div class="row"><label>ClientID（开放平台应用 ID）</label><input class="input" v-model="pOpts.client_id" style="width: 100%" /></div>
          <div class="row"><label>ClientSecret</label><input class="input" v-model="pOpts.client_secret" :placeholder="secretPh('client_secret')" autocomplete="new-password" style="width: 100%" /></div>
          <div class="row">
            <label>refresh_token</label>
            <div style="display: flex; gap: 8px"><input class="input" v-model="pOpts.refresh_token" :placeholder="secretPh('refresh_token', '扫码授权后自动保存，也可手动粘贴')" autocomplete="off" style="flex: 1" /><button class="btn" @click="startAuth()">扫码授权</button></div>
          </div>
        </template>
      </template>
      <template v-else-if="editPolicy.type === 'baidu'">
        <div class="row"><label>AppKey</label><input class="input" v-model="pOpts.client_id" style="width: 100%" /></div>
        <div class="row"><label>SecretKey</label><input class="input" v-model="pOpts.client_secret" :placeholder="secretPh('client_secret')" autocomplete="new-password" style="width: 100%" /></div>
        <div class="row">
          <label>access_token</label>
          <div style="display: flex; gap: 8px"><input class="input" v-model="pOpts.access_token" :placeholder="secretPh('access_token', '扫码授权后自动保存，也可手动粘贴')" autocomplete="off" style="flex: 1" /><button class="btn" @click="startAuth()">扫码授权</button></div>
        </div>
        <div class="row">
          <label style="display: flex; align-items: center; gap: 8px; cursor: pointer">
            <input type="checkbox" :checked="pOpts.allow_upload === 'true'" @change="pOpts.allow_upload = ($event.target as HTMLInputElement).checked ? 'true' : 'false'" />
            <span>允许上传（需百度开放平台应用已获上传接口白名单）</span>
          </label>
        </div>
      </template>
      <template v-else-if="editPolicy.type === 'tianyi'">
        <div class="ac-guide">天翼云盘已停用（历史遗留策略），仅可修改名称、盘符或状态，原配置保持不变。</div>
      </template>
      <!-- 扫码授权面板：二维码 = 厂商授权页地址（带签名 state），手机扫码→授权→厂商重定向回 /api/cloud/callback 自动完成 -->
      <div v-if="qrImg" class="qr-panel">
        <img :src="qrImg" alt="授权二维码" />
        <div class="qr-actions">
          <a v-if="!(editPolicy.type === 'aliyun' && aliyunMode() === 'public')" :href="qrUrl" target="_blank" rel="noopener">手机不便？点此在电脑浏览器打开授权页</a>
          <button class="btn" style="padding: 2px 10px" @click="stopQr">取消</button>
        </div>
        <div class="qr-actions" style="justify-content: center" v-if="editPolicy.type !== 'aliyun' || aliyunMode() === 'direct'">
          <a href="#" @click.prevent="startAuth(true)">手机无法访问本站？改用「粘贴授权码」模式</a>
        </div>
      </div>
      <div v-if="authMsg" style="font-size: 12px; color: var(--theme-2); margin-bottom: 10px; word-break: break-all">{{ authMsg }}</div>
      <div class="ac-guide">
        <template v-if="editPolicy.type === 'pan123'">
          <b>123云盘开通步骤：</b>
          ① 访问 <a href="https://www.123pan.com/developer" target="_blank">123 开放平台</a> 注册开发者
          ② 创建应用获取 ClientID / ClientSecret 填入上方
          ③ 挂载后点「测通」验证连通
        </template>
        <template v-else-if="editPolicy.type === 'aliyun'">
          <template v-if="aliyunMode() === 'public'">
            <b>阿里云盘公共授权（推荐）：</b>
            ① 阿里云盘开放平台个人开发者已暂停申请，此模式<strong>无需 ClientID / ClientSecret</strong>
            ② 点上方「扫码授权」→ 用手机阿里云盘 App 扫描二维码并确认授权 → 授权成功后 refresh_token 自动回填保存
            ③ 也可手动粘贴 AList / OpenList 授权取得的 refresh_token，再点「挂载 / 保存」→ 在列表点「测通」验证连通。令牌若刷新轮换会自动回写保存
          </template>
          <template v-else>
            <b>阿里云盘自建应用直连（仅已获批开发者）：</b>
            ① 前往 <a href="https://open.alipan.com" target="_blank">阿里云盘开放平台</a>，使用已获批应用填写 ClientID / ClientSecret
            ② 在应用安全设置中添加回调地址：<code>本站公开地址 + /api/cloud/callback</code>（站点设置 → 公开地址须手机可访问）
            ③ 点「扫码授权」→ 用阿里云盘 App / 手机浏览器扫码并确认授权 → 自动回填 refresh_token
            ④ 保存后点列表「测通」验证连通
          </template>
        </template>
        <template v-else-if="editPolicy.type === 'baidu'">
          <b>百度网盘挂载教程：</b>
          ① 前往 <a href="https://pan.baidu.com/union/" target="_blank">百度网盘开放平台</a> 创建应用，获得 AppID / SecretKey 填入上方
          ② 在应用的「安全设置」里添加回调地址：<code>本站公开地址 + /api/cloud/callback</code>
          ③ 点「扫码授权」→ 用手机系统相机/浏览器扫码打开授权页，或用电脑浏览器打开链接，登录百度账号并确认授权 → 绑定成功自动回填（不要用百度网盘 App 直接扫此授权码）
          ④ 如需上传文件，需在百度开放平台为应用申请「上传接口白名单」；获批后勾选上方「允许上传」即可
          ⑤ 未获批或未勾选时，挂载为只读模式（查看/下载不受限）
        </template>
      </div>
      </div>
      <div class="actions">
        <button class="btn" @click="closePolicy">取消</button>
        <button class="btn primary" @click="createPolicy">{{ editPolicy.id ? '保存' : '挂载' }}</button>
      </div>
    </div>
  </div>
</template>

<script setup lang="ts">
import { policyShow, editPolicy, pOpts, policySecretSet, authMsg, qrImg, qrUrl, storageInfo, policyPathTouched, startAuth, stopQr, closePolicy, createPolicy, onPolicyLetterChange, resetPolicyRootToDefault } from './state'
function secretPh(key: string, fallback = '未设置') {
  return policySecretSet.value.includes(key) ? '已保存，留空保持原值' : fallback
}
async function copyRootPath() {
  try { await navigator.clipboard.writeText(String(editPolicy.value.rootPath || '')) } catch { /* 剪贴板不可用时用户仍可手动复制 */ }
}
function aliyunMode() {
  const explicit = (pOpts.value.auth_mode || '').trim()
  if (explicit) return explicit
  // 兼容旧数据：填过自建应用凭据的按 direct 展示，其余默认 public
  if (pOpts.value.client_id && policySecretSet.value.includes('client_secret')) return 'direct'
  return 'public'
}
</script>
