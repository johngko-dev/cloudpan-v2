<template>
  <!-- 用户个人权限例外：继承用户组 / 管理员单独允许（覆盖组） / 个人禁用（只收紧） -->
  <div class="dialog-mask" v-if="permShow" @click.self="permShow = false">
    <div class="dialog" style="width: 720px; max-width: 94vw">
      <h3>应用权限 — {{ permUser?.username }}</h3>
      <div class="dialog-body" style="max-height: 62vh; overflow: auto">
        <div class="row" style="color: var(--text-3); font-size: 12px; line-height: 1.6">
          权限来源：用户组授权 + 个人例外。普通用户只能个人禁用，不能自行放开；「单独允许」仅管理员可设，会覆盖用户组未授权项。保存后立即生效并失效该用户旧插件会话。
        </div>
        <div class="row" style="font-size: 12px">
          当前用户组：<b>{{ permDetail?.groupCore?.length || 0 }}</b> 个核心功能 · <b>{{ permDetail?.groupApps?.length || 0 }}</b> 个插件 ·
          <b>{{ permDetail?.groupPolicyIds?.length || 0 }}</b> 个存储盘（最终有效：{{ permDetail?.effective?.coreFeatures?.length || 0 }} 核心 /
          {{ permDetail?.effective?.allowedApps?.length || 0 }} 插件 / {{ permDetail?.effective?.allowedPolicies?.length || 0 }} 存储）
        </div>
        <div style="display: flex; gap: 8px; margin: 8px 0">
          <button class="btn" :class="{ primary: permTab === 'core' }" @click="permTab = 'core'">核心功能</button>
          <button class="btn" :class="{ primary: permTab === 'plugin' }" @click="permTab = 'plugin'">应用中心插件</button>
        </div>
        <template v-if="permTab === 'core'">
          <div class="perm-grid">
            <div v-for="a in accessMatrix.core" :key="a.key" class="perm-item"
                 :class="{ allow: permMode('core:' + a.key) === 'allow', deny: permMode('core:' + a.key) === 'deny' }">
              <span class="perm-name">{{ a.name }}
                <small style="color: var(--text-3)">{{ permDetail?.groupCore?.includes(a.key) ? '（组已允许）' : '（组未授权）' }}</small>
              </span>
              <div class="perm-seg">
                <button class="perm-btn" :class="{ on: permMode('core:' + a.key) === 'inherit' }" @click="setPerm('core:' + a.key, 'inherit')">继承</button>
                <button class="perm-btn" :class="{ on: permMode('core:' + a.key) === 'allow' }" @click="setPerm('core:' + a.key, 'allow')">单独允许</button>
                <button class="perm-btn" :class="{ on: permMode('core:' + a.key) === 'deny' }" @click="setPerm('core:' + a.key, 'deny')">禁用</button>
              </div>
            </div>
          </div>
        </template>
        <template v-else>
          <div class="perm-grid">
            <div v-for="a in accessMatrix.plugins" :key="a.appId" class="perm-item"
                 :class="{ allow: permMode(a.appId) === 'allow', deny: permMode(a.appId) === 'deny' }">
              <span class="perm-name">{{ a.name }}
                <small style="color: var(--text-3)">{{ permDetail?.groupApps?.includes(a.appId) ? '（组已允许）' : '（组未授权）' }} · {{ !a.installed ? '未安装' : a.ready ? '就绪' : a.status }}</small>
              </span>
              <div class="perm-seg">
                <button class="perm-btn" :class="{ on: permMode(a.appId) === 'inherit' }" @click="setPerm(a.appId, 'inherit')">继承</button>
                <button class="perm-btn" :class="{ on: permMode(a.appId) === 'allow' }" :disabled="!a.installed" @click="setPerm(a.appId, 'allow')">单独允许</button>
                <button class="perm-btn" :class="{ on: permMode(a.appId) === 'deny' }" :disabled="!a.installed" @click="setPerm(a.appId, 'deny')">禁用</button>
              </div>
            </div>
          </div>
        </template>
      </div>
      <div class="actions">
        <button class="btn" @click="permShow = false" :disabled="savingPerms">取消</button>
        <button class="btn primary" @click="savePerms" :disabled="savingPerms">{{ savingPerms ? '保存中…' : '保存' }}</button>
      </div>
    </div>
  </div>
</template>

<script setup lang="ts">
import { permShow, permUser, permTab, permDetail, accessMatrix, permMode, setPerm, savePerms, savingPerms } from './state'
</script>
