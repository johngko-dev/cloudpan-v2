<template>
  <!-- 仪表盘：统计卡 + 系统资源（实时采样）+ 存储概览 -->
  <h2 class="ac-h2">仪表盘</h2>
  <div class="ac-cards ac-stats-grid">
    <div class="ac-card ac-stat">
      <div class="ac-stat-num">{{ dash.users ?? '-' }}</div>
      <div class="ac-stat-lbl">用户总数</div>
    </div>
    <div class="ac-card ac-stat">
      <div class="ac-stat-num">{{ dash.policies ?? '-' }}</div>
      <div class="ac-stat-lbl">已挂载存储</div>
    </div>
    <div class="ac-card ac-stat">
      <div class="ac-stat-num">{{ dash.shares ?? '-' }}</div>
      <div class="ac-stat-lbl">分享总数</div>
    </div>
    <div class="ac-card ac-stat">
      <div class="ac-stat-num">{{ fmtBytes(dash.usedBytes) }}</div>
      <div class="ac-stat-lbl">全站逻辑用量</div>
      <div style="font-size: 11px; color: var(--text-3); margin-top: 4px">
        本地去重物理 {{ fmtBytes(dash.physicalBytes ?? 0) }}<template v-if="(dash.cloudBytes ?? 0) > 0"> · 云盘 {{ fmtBytes(dash.cloudBytes) }}</template>
      </div>
    </div>
    <div class="ac-card ac-stat">
      <div class="ac-stat-num">{{ dash.weekUsers ?? '-' }}</div>
      <div class="ac-stat-lbl">本周新增</div>
    </div>
  </div>

  <div class="ac-card activity-card">
    <div class="ac-row-title activity-head">
      <div><span>近 7 天活跃趋势</span><small>操作次数与每日活跃用户</small></div>
      <button class="tool-btn" title="刷新趋势" @click="loadActivity"><AppIcon name="refresh" :size="14" />刷新</button>
    </div>
    <div v-if="activityMsg" class="activity-state">{{ activityMsg }} <button class="btn" @click="loadActivity">重试</button></div>
    <div v-else-if="!activity.days.length" class="activity-state">正在汇总活跃数据…</div>
    <template v-else>
      <div class="activity-summary">
        <span><b>{{ totalOperations }}</b> 次操作</span>
        <span><b>{{ chart.maxActiveUsers }}</b> 人单日最高活跃</span>
        <span><b>{{ totalNewUsers }}</b> 位新增用户</span>
        <span class="activity-note" v-if="activity.truncated">日志量较大，当前按最近 20,000 条统计</span>
      </div>
      <div class="activity-chart">
        <svg viewBox="0 0 720 170" role="img" aria-label="近七天操作次数和活跃用户趋势图">
          <line v-for="y in [12, 61, 110, 158]" :key="y" x1="14" :y1="y" x2="706" :y2="y" class="activity-gridline" />
          <polyline :points="chart.userPoints" class="activity-line users" />
          <polyline :points="chart.operationPoints" class="activity-line operations" />
          <circle v-for="(p, i) in operationDots" :key="'o' + i" :cx="p[0]" :cy="p[1]" r="4" class="activity-dot operations"><title>{{ activity.days[i].date }}：{{ activity.days[i].operations }} 次操作</title></circle>
          <circle v-for="(p, i) in userDots" :key="'u' + i" :cx="p[0]" :cy="p[1]" r="3.5" class="activity-dot users"><title>{{ activity.days[i].date }}：{{ activity.days[i].activeUsers }} 位活跃用户</title></circle>
        </svg>
        <div class="activity-labels"><span v-for="d in activity.days" :key="d.date" :title="`${d.newUsers} 位新增用户`">{{ activityDateLabel(d.date) }}</span></div>
      </div>
      <div class="activity-legend"><span><i class="operations"></i>操作次数</span><span><i class="users"></i>活跃用户</span><small>悬停数据点查看当日详情</small></div>
    </template>
  </div>

  <!-- 系统资源（实时采样，3s 轮询） -->
  <div class="ac-card sys-card" style="margin-top: 14px; padding: 16px 20px">
    <div class="ac-row-title">
      系统资源
      <span class="sys-live" v-if="sys && !sysMsg">实时</span>
      <span class="sys-live off" v-else-if="sysMsg">已停用</span>
    </div>
    <div v-if="sysMsg" class="sys-muted">{{ sysMsg }}</div>
    <div v-else-if="!sys" class="sys-muted">正在采样…</div>
    <div v-else class="sys-grid">
      <div class="sys-col">
        <div class="sys-block">
          <div class="sys-line"><span class="sys-name">CPU</span><span class="sys-val">{{ sys.cpuPct }}%</span></div>
          <div class="ac-progress"><div class="ac-progress-fill" :style="{ width: Math.min(100, sys.cpuPct) + '%' }"></div></div>
          <div class="sys-sub">{{ sys.model || '处理器' }} · {{ sys.cores }} 核</div>
          <div class="sys-cores" v-if="sys.perCore?.length">
            <div v-for="(p, i) in sys.perCore.slice(0, 16)" :key="i" class="sys-core" :title="'核心 ' + (Number(i) + 1) + ': ' + p + '%'">
              <div class="sys-core-fill" :style="{ height: Math.max(5, Math.min(100, p)) + '%' }"></div>
            </div>
            <span v-if="sys.perCore.length > 16" class="sys-core-more">×{{ sys.perCore.length }}</span>
          </div>
        </div>
        <div class="sys-block">
          <div class="sys-line"><span class="sys-name">内存</span><span class="sys-val">{{ fmt(sys.memUsed) }} / {{ fmt(sys.memTotal) }} · {{ sys.memPct }}%</span></div>
          <div class="ac-progress"><div class="ac-progress-fill" :style="{ width: Math.min(100, sys.memPct) + '%' }"></div></div>
        </div>
        <div class="sys-block">
          <div class="ac-kv"><span>主机名</span><b>{{ sys.hostname }}</b></div>
          <div class="ac-kv"><span>系统</span><b>{{ sys.platform }} {{ sys.kernel }}</b></div>
          <div class="ac-kv"><span>运行时长</span><b>{{ fmtUptime(sys.uptime) }}</b></div>
        </div>
      </div>
      <div class="sys-col">
        <div class="sys-block">
          <div class="sys-line"><span class="sys-name">磁盘</span></div>
          <div v-for="d in sys.disks" :key="d.mount" class="sys-disk">
            <div class="sys-disk-head">
              <span class="sys-disk-name" :title="d.mount">{{ d.mount }}{{ d.label ? ' · ' + d.label : '' }}</span>
              <span class="sys-disk-num">{{ fmt(d.used) }} / {{ fmt(d.total) }} · {{ d.pct }}%</span>
            </div>
            <div class="ac-progress"><div class="ac-progress-fill" :class="{ warn: d.pct > 85 }" :style="{ width: Math.max(2, Math.min(100, d.pct)) + '%' }"></div></div>
          </div>
          <div v-if="!sys.disks.length" class="sys-muted">未检测到磁盘</div>
        </div>
        <div class="sys-block">
          <div class="sys-line"><span class="sys-name">网络</span></div>
          <div v-for="n in sys.nets" :key="n.name" class="sys-net">
            <span class="sys-net-name">{{ n.name }}</span>
            <span class="sys-rx">↓ {{ fmtRate(n.rxRate) }}</span>
            <span class="sys-tx">↑ {{ fmtRate(n.txRate) }}</span>
          </div>
          <div v-if="!sys.nets.length" class="sys-muted">暂无活动的网络接口</div>
        </div>
      </div>
    </div>
  </div>

  <div class="ac-card" style="margin-top: 14px; padding: 16px 20px">
    <div class="ac-row-title">存储概览</div>
    <div v-for="p in policies" :key="p.id" style="margin: 12px 0">
      <div style="display: flex; justify-content: space-between; font-size: 12.5px; margin-bottom: 6px">
        <span style="font-weight: 600">{{ p.name }} ({{ p.letter }})</span>
        <span style="color: var(--text-3)">
          {{ fmtBytes(p.usageBytes ?? 0) }} 逻辑已用<template v-if="p.type === 'local'"> · 物理 {{ fmtBytes(p.physicalBytes ?? 0) }}</template> · {{ typeName(p.type) }}
        </span>
      </div>
      <div class="ac-progress"><div class="ac-progress-fill" :style="{ width: policyPct(p) + '%' }"></div></div>
    </div>
    <div v-if="!policies.length" style="color: var(--text-3); font-size: 12.5px">尚未挂载存储</div>
  </div>
</template>

<script setup lang="ts">
import { computed } from 'vue'
import AppIcon from '../../components/AppIcon.vue'
import { dash, sys, sysMsg, policies, activity, activityMsg, loadActivity } from './state'
import { fmt, fmtGB, fmtBytes, fmtUptime, fmtRate, typeName } from './format'
import { activityDateLabel, buildActivityChart } from './activity'

const chart = computed(() => buildActivityChart(activity.value.days))
const totalOperations = computed(() => activity.value.days.reduce((n, d) => n + d.operations, 0))
const totalNewUsers = computed(() => activity.value.days.reduce((n, d) => n + d.newUsers, 0))
function policyPct(p: { usageBytes: number; quotaBytes?: number; totalBytes?: number }): number {
  const total = Number(p.quotaBytes || p.totalBytes || 0)
  if (total <= 0) return p.usageBytes > 0 ? 100 : 0
  return Math.max(2, Math.min(100, p.usageBytes / total * 100))
}
function dots(points: string): string[][] {
  return points ? points.split(' ').map(p => p.split(',')) : []
}
const operationDots = computed(() => dots(chart.value.operationPoints))
const userDots = computed(() => dots(chart.value.userPoints))
</script>
