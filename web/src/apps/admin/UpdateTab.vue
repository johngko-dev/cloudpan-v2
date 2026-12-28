<template>
  <!-- 系统更新（仅 GitHub 公开免费版）：固定公开核心仓库，按部署形态区分二进制版与源码版 -->
  <h2 class="ac-h2">系统更新</h2>
  <div class="ac-card" style="padding: 20px 24px">
    <div class="ac-set-title">当前版本</div>
    <div class="ac-set-row">
      <div class="ac-set-lbl"><b>运行版本</b><span>构建时注入的版本号（dev = 本地开发构建）</span></div>
      <div style="display: flex; gap: 10px; align-items: center">
        <b style="font-size: 14px">{{ updStatus.current || updInfo.current || '…' }}</b>
        <span v-if="updateMode" class="ac-badge">{{ updateMode === 'source' ? '源码版' : '二进制版' }}</span>
      </div>
    </div>
    <div class="ac-set-row">
      <div class="ac-set-lbl"><b>发布仓库</b><span>固定为公开核心仓库 johngko-dev/cloudpan-v2 的 vX.Y.Z 核心 Release（自动跳过其它产品 Release）</span></div>
      <span style="font-size: 12.5px; color: var(--text-2); font-family: ui-monospace, monospace">johngko-dev/cloudpan-v2</span>
    </div>
    <div class="ac-set-row">
      <div class="ac-set-lbl"><b>下载代理前缀</b><span>可选，如 https://ghproxy.example.com 或自建镜像；只拼接在 GitHub 资产下载地址前，留空 = 直连</span></div>
      <div style="display: flex; gap: 8px; align-items: center">
        <input class="input" type="password" autocomplete="new-password" v-model="settings.update_proxy" @input="onSecretInput('update_proxy')" :disabled="settingsSecretClear.update_proxy" style="width: 340px"
          :placeholder="settingsSecrets.update_proxy ? '已保存，留空保持不变' : '留空 = 直连 GitHub'" />
        <button v-if="settingsSecrets.update_proxy" class="mini-btn" @click="toggleSecretClear('update_proxy')">{{ settingsSecretClear.update_proxy ? '撤销清除' : '清除' }}</button>
        <button class="btn" @click="saveUpdSource"><AppIcon name="check" :size="14" />保存</button>
      </div>
    </div>
    <div class="ac-set-sep"></div>
    <div class="ac-set-title">更新方式</div>
    <div class="ac-set-row" style="align-items: flex-start">
      <div class="ac-set-lbl">
        <b>{{ updateMode === 'source' ? '源码版更新' : '二进制版更新' }}</b>
        <span v-if="updateMode === 'source'">下载源码包 → 校验 SHA256 → 在暂存目录构建前端与后端（期间服务不中断）→ 停止服务 → 备份 → 同步源码与新二进制（保留 env.local 与数据）→ 启动 → 健康检查；失败自动回滚旧二进制</span>
        <span v-else>下载当前平台二进制发布包 → 校验 SHA256 → 停止服务 → 备份旧程序与管理脚本 → 替换 → 启动 → 健康检查；失败自动回滚旧版本</span>
      </div>
    </div>
    <div class="ac-set-sep"></div>
    <div class="ac-set-title">检查与更新</div>
    <div class="ac-set-row" style="align-items: flex-start">
      <div class="ac-set-lbl"><b>最新可用版本</b><span>点击「检查更新」查询公网核心版本</span></div>
      <div style="display: flex; flex-direction: column; gap: 8px; align-items: flex-start">
        <div style="display: flex; gap: 8px; align-items: center">
          <button class="btn" :disabled="updChecking || updBusy" @click="checkUpdate">{{ updChecking ? '检查中…' : '检查更新' }}</button>
          <button v-if="updInfo.hasUpdate" class="btn primary" :disabled="updBusy || updInfo.canUpdate === false" :title="updInfo.canUpdate === false ? '当前环境未通过更新前预检，请先处理下方提示' : ''" @click="startUpdate">
            <AppIcon name="download" :size="14" />{{ updBusy ? '更新中…' : '下载并更新' }}
          </button>
          <span v-if="updInfo.checkedAt && !updInfo.hasUpdate && !updBusy" style="font-size: 12px; color: var(--success)">已是最新版本</span>
        </div>
        <div v-if="updInfo.latest" style="font-size: 12.5px; color: var(--text-2)">
          最新 <b>{{ updInfo.latest }}</b>（当前 {{ updInfo.current }}）
          <span v-if="updInfo.release?.size"> · {{ fmtBytes(updInfo.release.size) }}</span>
          <span v-if="updInfo.release?.asset"> · {{ updInfo.release.asset }}</span>
        </div>
        <div v-if="updInfo.release?.notes" class="upd-notes">{{ updInfo.release.notes.slice(0, 400) }}{{ updInfo.release.notes.length > 400 ? '…' : '' }}</div>
        <div v-if="updInfo.hasUpdate && (updInfo.writable === false || (updInfo.toolchain && !updInfo.toolchain.ok))" class="ac-guide" style="color: var(--danger)">
          <b>更新前预检未通过，暂不能更新：</b>
          <div v-if="updInfo.writable === false">安装目录不可写，请检查服务运行用户权限</div>
          <div v-for="m in (updInfo.blockReasons || [])" :key="m">{{ m }}</div>
          安装所需工具后重新检查更新即可。
        </div>
        <div v-else-if="updInfo.mode === 'source' && updInfo.toolchain?.ok" style="font-size: 12px; color: var(--text-3)">
          构建环境：Go {{ updInfo.toolchain.go.version }} · Node {{ updInfo.toolchain.node.version }} · npm {{ updInfo.toolchain.npm.version }}
        </div>
        <div v-if="updBusy" style="width: 360px">
          <div style="height: 8px; border-radius: 4px; background: rgba(127,127,127,.18); overflow: hidden">
            <div style="height: 100%; background: var(--theme-1, #3b91d8); transition: width 300ms"
              :style="{ width: Math.max(2, Math.min(100, updStatus.progress || 0)) + '%' }"></div>
          </div>
          <div style="font-size: 12px; color: var(--text-3); margin-top: 5px">
            {{ updMsgText }}
            <template v-if="updStatus.status === 'downloading'">
              · {{ fmtBytes(updStatus.received) }}{{ updStatus.total ? ' / ' + fmtBytes(updStatus.total) : '' }}
              <span v-if="updStatus.speed"> · {{ fmtRate(updStatus.speed) }}</span>
            </template>
          </div>
        </div>
        <div v-if="updStatus.status === 'failed' || updStatus.status === 'rolled_back'" style="font-size: 12.5px; color: var(--danger)">
          {{ updStatus.error || updStatus.msg }}
        </div>
      </div>
    </div>
    <div class="ac-set-sep"></div>
    <div class="ac-set-title">更新记录</div>
    <table v-if="updHistory.length" class="file-list" style="width: 100%; border-collapse: collapse; font-size: 12.5px">
      <tr v-for="h in updHistory" :key="h.id">
        <td style="padding: 7px 10px">{{ new Date(h.createdAt).toLocaleString() }}</td>
        <td style="padding: 7px 10px">{{ h.mode === 'source' ? '源码版' : '二进制版' }}</td>
        <td style="padding: 7px 10px">{{ h.from || '?' }} → <b>{{ h.to }}</b></td>
        <td style="padding: 7px 10px">
          <template v-if="h.status === 'success'">✅ 成功</template>
          <template v-else-if="h.status === 'running'">⏳ 进行中</template>
          <template v-else-if="h.status === 'rolled_back'">⚠️ 已回滚（{{ h.error || '新版本未通过健康检查' }}）</template>
          <template v-else>❌ {{ h.error || '失败' }}</template>
        </td>
      </tr>
    </table>
    <div v-else style="font-size: 12.5px; color: var(--text-3); padding: 8px 2px">暂无更新记录</div>
  </div>
</template>

<script setup lang="ts">
import { computed } from 'vue'
import AppIcon from '../../components/AppIcon.vue'
import {
  settings, settingsSecrets, settingsSecretClear, toggleSecretClear, onSecretInput,
  updStatus, updInfo, updHistory, updChecking, updBusy, updMsgText,
  checkUpdate, startUpdate, saveUpdSource
} from './state'
import { fmtBytes, fmtRate } from './format'

const updateMode = computed(() => updStatus.value.mode || updInfo.value.mode || '')
</script>
