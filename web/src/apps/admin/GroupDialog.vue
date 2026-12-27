<template>
  <!-- 新建 / 编辑用户组：基础属性 + 显式权限（存储盘 / 核心功能 / 应用中心插件，默认全不授权） -->
  <div class="dialog-mask" v-if="groupShow" @click.self="groupShow = false">
    <div class="dialog" style="width: 760px; max-width: 94vw">
      <h3>{{ editGroup.id ? '编辑' : '新建' }}用户组</h3>
      <div class="dialog-tabs" style="display: flex; gap: 8px; margin: 8px 0 12px">
        <button class="btn" :class="{ primary: groupTab === 'basic' }" @click="groupTab = 'basic'">基础设置</button>
        <button class="btn" :class="{ primary: groupTab === 'access' }" @click="groupTab = 'access'">权限授权（{{ accessCount }}）</button>
      </div>
      <div class="dialog-body" style="max-height: 62vh; overflow: auto">
        <template v-if="groupTab === 'basic'">
          <div class="row"><label>名称</label><input class="input" v-model="editGroup.name" style="width: 100%" /></div>
          <div class="row">
            <label>默认单盘配额 MB（0 = 不限）</label>
            <input class="input" type="number" min="0" v-model.number="editGroup.quotaMB" style="width: 100%" />
            <div class="ac-guide" style="margin-top: 4px">该额度对组内已授权的<strong>每个存储盘分别生效</strong>（例如本地盘 10240MB、百度网盘 102400MB 可在下方「权限授权 → 存储盘」逐个单独设置；这里是不单独设置时的默认值）。</div>
          </div>
          <div class="row" style="display: grid; grid-template-columns: 1fr 1fr; gap: 8px">
            <div><label>下载速度 KB/s（0 不限速）</label><input class="input" type="number" v-model.number="editGroup.downloadSpeedKB" style="width: 100%" /></div>
            <div><label>回收站保留天数（0 永久）</label><input class="input" type="number" v-model.number="editGroup.recycleRetentionDays" style="width: 100%" /></div>
          </div>
          <div class="row" style="display: grid; grid-template-columns: 1fr 1fr; gap: 8px">
            <div><label>版本保留数（-1 不限）</label><input class="input" type="number" v-model.number="editGroup.keepVersions" style="width: 100%" /></div>
            <div><label>版本保留天数（0 永久）</label><input class="input" type="number" v-model.number="editGroup.versionRetentionDays" style="width: 100%" /></div>
          </div>
          <div class="row" style="display: grid; grid-template-columns: 1fr 1fr; gap: 8px">
            <label style="display: flex; gap: 6px; align-items: center"><input type="checkbox" v-model="editGroup.allowShare" />允许分享</label>
            <label style="display: flex; gap: 6px; align-items: center"><input type="checkbox" v-model="editGroup.allowWebdav" />允许 WebDAV</label>
            <label style="display: flex; gap: 6px; align-items: center"><input type="checkbox" v-model="editGroup.allowArchive" />允许压缩解压</label>
            <label style="display: flex; gap: 6px; align-items: center"><input type="checkbox" v-model="editGroup.allowOffline" />允许离线下载</label>
            <label style="display: flex; gap: 6px; align-items: center"><input type="checkbox" v-model="editGroup.shareAllowDownload" />分享可下载</label>
            <label style="display: flex; gap: 6px; align-items: center" title="成员仅可查看/下载自己的盘，不能新建/上传/移动/删除（管理员豁免；不影响他人授予的可写共享）"><input type="checkbox" v-model="editGroup.readOnly" />只读（仅查看/下载）</label>
          </div>
          <div class="row"><label>备注</label><input class="input" v-model="editGroup.remark" style="width: 100%" /></div>
        </template>

        <template v-else>
          <div class="row" style="color: var(--text-3); font-size: 12px; line-height: 1.6">
            权限默认全部关闭，只有这里显式勾选且实例已启用/安装就绪的项目，组内成员才可使用；管理员可在用户「权限」里做个人禁用或单独允许，变更立即生效。
          </div>

          <div class="row" style="display: flex; gap: 8px; margin-bottom: 12px; flex-wrap: wrap">
            <button class="btn" :class="{ primary: accessTab === 'policy' }" @click="accessTab = 'policy'">存储盘（{{ (editGroup.policyIds || []).length }}）</button>
            <button class="btn" :class="{ primary: accessTab === 'core' }" @click="accessTab = 'core'">核心功能（{{ (editGroup.core || []).length }}）</button>
            <button class="btn" :class="{ primary: accessTab === 'plugin' }" @click="accessTab = 'plugin'">应用中心插件（{{ (editGroup.plugins || []).length }}）</button>
          </div>

          <div class="row" v-if="accessTab === 'policy'">
            <div style="display: flex; justify-content: space-between; align-items: center">
              <label>存储盘访问（{{ (editGroup.policyIds || []).length }}）</label>
              <div><button class="btn" style="padding: 2px 8px" @click="bulkGroupAccess('policy', 'all')">全选</button>
                <button class="btn" style="padding: 2px 8px" @click="bulkGroupAccess('policy', 'none')">清空</button></div>
            </div>
            <div style="color: var(--text-3); font-size: 12px; margin-bottom: 6px">
              默认不勾选任何存储。管理员挂载的云盘（百度/阿里等）授权后，每位普通用户只能看到并操作自己网盘内自动创建的个人目录，管理员始终看全盘。
            </div>
            <div class="perm-grid" style="grid-template-columns: 1fr; gap: 8px">
              <div v-for="p in accessMatrix.policies" :key="p.id" class="perm-item"
                     :style="{ opacity: p.status === 'disabled' ? 0.5 : 1, padding: '8px 10px' }">
                <div style="display: flex; gap: 6px; align-items: center; flex-wrap: wrap">
                  <label style="display: flex; gap: 6px; align-items: center; cursor: pointer; flex: 1; min-width: 180px">
                    <input type="checkbox" :checked="(editGroup.policyIds || []).includes(p.id)" :disabled="p.status === 'disabled'"
                           @change="toggleGroupPolicy(p.id, ($event.target as HTMLInputElement).checked)" />
                    <span>{{ p.name }}（{{ p.letter }}: {{ p.type }}）</span>
                  </label>
                  <span v-if="p.status === 'disabled'" style="font-size: 11px; color: var(--text-3)">已停用</span>
                  <span v-else-if="p.isolated" style="font-size: 11px; color: #2f7ddf" title="普通用户仅可访问自己的个人子目录">个人目录隔离</span>
                </div>
                <div v-if="(editGroup.policyIds || []).includes(p.id)" style="display: flex; gap: 8px; align-items: center; margin-top: 8px; padding-left: 22px; flex-wrap: wrap; font-size: 12px">
                  <span style="color: var(--text-3)">本盘配额</span>
                  <select class="input" style="width: auto; padding: 3px 6px"
                          :value="groupPolicyQuotaMode(p.id)" @change="setGroupPolicyQuotaMode(p.id, ($event.target as HTMLSelectElement).value)">
                    <option value="default">跟随组默认（{{ editGroup.quotaMB > 0 ? editGroup.quotaMB + ' MB' : '不限' }}）</option>
                    <option value="unlimited">本盘不限</option>
                    <option value="limited">本盘自定义上限</option>
                  </select>
                  <template v-if="groupPolicyQuotaMode(p.id) === 'limited'">
                    <input class="input" type="number" min="0.01" step="0.5" style="width: 110px; padding: 3px 6px"
                           :value="groupPolicyQuotaGB(p.id)"
                           @input="setGroupPolicyQuotaGB(p.id, Number(($event.target as HTMLInputElement).value))" />
                    <span>GB</span>
                  </template>
                </div>
              </div>
              <span v-if="!accessMatrix.policies.length" style="color: var(--text-3)">暂无存储策略</span>
            </div>
          </div>

          <div class="row" v-if="accessTab === 'core'">
            <div style="display: flex; justify-content: space-between; align-items: center">
              <label>核心功能（{{ (editGroup.core || []).length }}）</label>
              <div><button class="btn" style="padding: 2px 8px" @click="bulkGroupAccess('core', 'all')">全选</button>
                <button class="btn" style="padding: 2px 8px" @click="bulkGroupAccess('core', 'none')">清空</button></div>
            </div>
            <div class="perm-grid">
              <label v-for="a in accessMatrix.core" :key="a.key" class="perm-item"
                     :style="{ opacity: a.enabled ? 1 : 0.55, display: 'flex', gap: '6px', alignItems: 'center', fontWeight: 'normal' }">
                <input type="checkbox" :checked="(editGroup.core || []).includes(a.key)" :disabled="!a.enabled"
                       @change="toggleGroupCore(a.key, ($event.target as HTMLInputElement).checked)" />
                <span>{{ a.name }}</span>
                <span v-if="!a.enabled" style="font-size: 11px; color: var(--text-3)">全局停用</span>
              </label>
            </div>
          </div>

          <div class="row" v-if="accessTab === 'plugin'">
            <div style="display: flex; justify-content: space-between; align-items: center">
              <label>应用中心插件（{{ (editGroup.plugins || []).length }}）</label>
              <div><button class="btn" style="padding: 2px 8px" @click="bulkGroupAccess('plugin', 'all')">全选</button>
                <button class="btn" style="padding: 2px 8px" @click="bulkGroupAccess('plugin', 'none')">清空</button></div>
            </div>
            <div class="perm-grid">
              <label v-for="a in accessMatrix.plugins" :key="a.appId" class="perm-item"
                     :title="a.installed ? `状态：${a.status}${a.statusMessage ? '（' + a.statusMessage + '）' : ''}` : '尚未安装，安装后再授权'"
                     :style="{ opacity: a.installed ? 1 : 0.5, display: 'flex', gap: '6px', alignItems: 'center', fontWeight: 'normal' }">
                <input type="checkbox" :checked="(editGroup.plugins || []).includes(a.appId)" :disabled="!a.installed"
                       @change="toggleGroupPlugin(a.appId, ($event.target as HTMLInputElement).checked)" />
                <span>{{ a.name }}</span>
                <span style="font-size: 11px" :style="{ color: a.ready ? '#2e9b5b' : '#c78117' }">
                  {{ !a.installed ? '未安装' : a.ready ? '就绪' : a.status === 'disabled' ? '已停用' : a.status === 'needs_config' ? '待配置' : a.status }}
                </span>
              </label>
              <span v-if="!accessMatrix.plugins.length" style="color: var(--text-3)">应用中心暂无插件</span>
            </div>
          </div>
        </template>
      </div>
      <div class="actions">
        <button class="btn" @click="groupShow = false" :disabled="savingGroup">取消</button>
        <button class="btn primary" @click="saveGroup" :disabled="savingGroup">{{ savingGroup ? '保存中…' : '保存' }}</button>
      </div>
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import {
  groupShow, editGroup, groupTab, accessMatrix, bulkGroupAccess, toggleGroupCore, toggleGroupPlugin,
  toggleGroupPolicy, saveGroup, savingGroup,
  groupPolicyQuotaMode, setGroupPolicyQuotaMode, groupPolicyQuotaGB, setGroupPolicyQuotaGB
} from './state'
const accessCount = computed(() => (editGroup.value.core?.length || 0) + (editGroup.value.plugins?.length || 0) + (editGroup.value.policyIds?.length || 0))
const accessTab = ref<'policy' | 'core' | 'plugin'>('policy')
watch(groupShow, (visible) => { if (visible) accessTab.value = 'policy' })
</script>
