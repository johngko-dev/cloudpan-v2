<template>
  <div class="cp-font-picker" :class="{ compact }">
    <button type="button" class="fp-trigger" data-testid="font-picker-trigger" @click="openPanel">
      <span class="fp-current">
        <span class="fp-current-name" :style="currentLoaded ? { fontFamily: displayFontFamily(current) } : undefined">
          {{ current?.alias || '加载字体库…' }}
        </span>
        <span v-if="current" class="fp-current-meta">{{ current.en }} · {{ current.weight }}</span>
      </span>
      <span class="fp-caret">▾</span>
    </button>

    <Teleport to="body">
      <div v-if="open" class="fp-backdrop" data-testid="font-picker-panel" @click.self="open = false">
        <div class="fp-panel" role="dialog" aria-modal="true" aria-label="选择字体">
          <div class="fp-head">
            <div>
              <div class="fp-title">内置字体库</div>
              <div class="fp-sub">
                共 {{ manifest?.counts.total || 0 }} 款 · 中文 {{ manifest?.counts.chinese || 0 }} · 西文 {{ manifest?.counts.latin || 0 }}
                · 自研 {{ manifest?.counts.selfDeveloped || 0 }} · 全部离线可用、免费商用
              </div>
            </div>
            <button type="button" class="fp-close" aria-label="关闭" @click="open = false">✕</button>
          </div>

          <div class="fp-preview-card">
            <input v-model="previewText" class="fp-preview-input" maxlength="80" placeholder="输入预览文字" />
            <div class="fp-preview-line" :style="previewStyle">{{ previewText || '永远相信美好的事情即将发生 Aa 123' }}</div>
            <div v-if="busyLoading" class="fp-loading">正在加载字体…</div>
          </div>

          <div class="fp-controls">
            <input v-model="query" class="fp-search" placeholder="搜索中文名 / 英文名 / 字体 ID" />
            <div class="fp-filters">
              <button v-for="f in filters" :key="f.id" type="button" class="fp-chip" :class="{ active: filter === f.id }" @click="filter = f.id">{{ f.label }}</button>
            </div>
          </div>

          <div class="fp-list" data-testid="font-picker-list">
            <div v-if="!manifest || !manifest.fonts.length" class="fp-empty">正在读取字体清单…</div>
            <template v-for="group in groupedFonts" :key="group.id">
              <div class="fp-group-title">{{ group.label }} <span>{{ group.fonts.length }}</span></div>
              <button
                v-for="f in group.fonts" :key="f.id" type="button" class="fp-row" :class="{ selected: f.id === currentId }"
                :data-font-id="f.id" @click="choose(f)" @mouseenter="schedulePreview(f)" @focus="schedulePreview(f)"
              >
                <span class="fp-row-main">
                  <span class="fp-row-name" :style="loadedIds.has(f.id) ? { fontFamily: displayFontFamily(f) } : undefined">{{ f.alias }}</span>
                  <span class="fp-row-en">{{ f.en }}</span>
                </span>
                <span class="fp-row-tags">
                  <span class="fp-tag">{{ f.weight }}</span>
                  <span v-if="f.category === 'self'" class="fp-tag fp-tag-self">自研</span>
                  <span v-else-if="f.category === 'derived'" class="fp-tag fp-tag-derived">OFL 衍生</span>
                  <span v-else class="fp-tag">{{ f.license }}</span>
                  <span v-if="f.coverage === 'partial'" class="fp-tag fp-tag-warn">缺字回退</span>
                  <span v-if="f.default" class="fp-tag fp-tag-default">默认</span>
                </span>
                <span class="fp-row-sample" :style="loadedIds.has(f.id) ? { fontFamily: displayFontFamily(f) } : undefined">
                  {{ f.group === 'zh' ? '云幕排版 Aa 123' : 'The quick brown fox 123' }}
                </span>
              </button>
            </template>
            <div v-if="manifest && manifest.fonts.length && !groupedFonts.length" class="fp-empty">没有匹配的字体</div>
          </div>
          <div class="fp-foot">
            标题/手写类字体字库有限，缺字时自动回退到思源黑体；所有字体随核心内置，断网也可正常使用。
          </div>
        </div>
      </div>
    </Teleport>
  </div>
</template>

<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import {
  DEFAULT_FONT_ID, FONT_CATEGORY_LABELS, displayFontFamily, ensureFontLoaded, isFontLoaded,
  loadFontManifest, onFontLoaded, resolveFontEntryFromManifest, type FontEntry, type FontManifest
} from './fontLibrary'

const props = withDefaults(defineProps<{
  modelValue?: string
  compact?: boolean
  previewText?: string
}>(), { modelValue: '', compact: false, previewText: '永远相信美好的事情即将发生 Aa 123' })
const emit = defineEmits<{
  (e: 'update:modelValue', value: string): void
  (e: 'select', entry: FontEntry): void
}>()

const manifest = ref<FontManifest | null>(null)
const open = ref(false)
const query = ref('')
const filter = ref('all')
const previewText = ref(props.previewText)
const busyLoading = ref(false)
const loadedIds = ref(new Set<string>())
let hoverTimer: number | null = null
let unlisten: (() => void) | null = null

const filters = [
  { id: 'all', label: '全部' },
  { id: 'common', label: '常用' },
  { id: 'zh', label: '中文' },
  { id: 'latin', label: '西文' },
  { id: 'display', label: '标题' },
  { id: 'calligraphy', label: '书法' },
  { id: 'handwriting', label: '手写' },
  { id: 'pixel', label: '像素' },
  { id: 'mono', label: '等宽' },
  { id: 'self', label: '自研' },
  { id: 'derived', label: '衍生' }
]

const current = computed<FontEntry | null>(() => {
  if (!manifest.value) return null
  return resolveFontEntryFromManifest(manifest.value, props.modelValue)
})
const currentId = computed(() => current.value?.id || '')
const currentLoaded = computed(() => loadedIds.value.has(currentId.value) || isFontLoaded(currentId.value))
const previewStyle = computed(() => currentLoaded.value && current.value
  ? { fontFamily: displayFontFamily(current.value) }
  : {})

function matchesFilter(f: FontEntry, id: string): boolean {
  switch (id) {
    case 'all': return true
    case 'common': return f.group === 'zh' && ['sans', 'serif', 'kai', 'rounded'].includes(f.category)
    case 'zh': return f.group === 'zh'
    case 'latin': return f.group === 'latin' && f.category !== 'self'
    case 'derived': return f.category === 'derived'
    default: return f.category === id
  }
}

const groupedFonts = computed(() => {
  const m = manifest.value
  if (!m) return []
  const q = query.value.trim().toLowerCase()
  const list = m.fonts.filter(f => {
    if (!matchesFilter(f, filter.value)) return false
    if (!q) return true
    return `${f.alias} ${f.en} ${f.id} ${f.category}`.toLowerCase().includes(q)
  })
  const order: string[] = []
  const groups: Record<string, FontEntry[]> = {}
  for (const f of list) {
    const key = filter.value === 'zh' || filter.value === 'common'
      ? (f.group === 'zh' ? 'zh' : 'latin')
      : filter.value === 'latin'
        ? f.category
        : f.group
    if (!groups[key]) { groups[key] = []; order.push(key) }
    groups[key].push(f)
  }
  const labelFor = (key: string) => key === 'zh' ? '中文字体' : key === 'latin' ? '西文字体' : (FONT_CATEGORY_LABELS[key] || key)
  return order.map(id => ({ id, label: labelFor(id), fonts: groups[id] }))
})

async function openPanel() {
  open.value = true
  if (!manifest.value) {
    manifest.value = await loadFontManifest()
  }
  if (current.value) void loadEntry(current.value, false)
}

function choose(f: FontEntry) {
  emit('update:modelValue', f.id)
  emit('select', f)
  void loadEntry(f, false)
  open.value = false
}

async function loadEntry(f: FontEntry, showBusy = true) {
  if (loadedIds.value.has(f.id) || isFontLoaded(f.id)) {
    loadedIds.value.add(f.id)
    return
  }
  if (showBusy) busyLoading.value = true
  try {
    await ensureFontLoaded(f.id)
    loadedIds.value.add(f.id)
    loadedIds.value = new Set(loadedIds.value)
  } finally {
    if (showBusy) busyLoading.value = false
  }
}

function schedulePreview(f: FontEntry) {
  if (loadedIds.value.has(f.id) || isFontLoaded(f.id)) return
  if (hoverTimer) window.clearTimeout(hoverTimer)
  hoverTimer = window.setTimeout(() => { void loadEntry(f, false) }, 140)
}

watch(() => props.modelValue, async () => {
  if (!manifest.value) manifest.value = await loadFontManifest()
  if (current.value) void loadEntry(current.value, false)
})

onMounted(async () => {
  unlisten = onFontLoaded(id => {
    loadedIds.value.add(id)
    loadedIds.value = new Set(loadedIds.value)
  })
  // 设置页可能未打开选择器，但当前值已有字体条目时在打开时才加载，避免首屏加载大字体
  if (props.modelValue && props.modelValue !== DEFAULT_FONT_ID) {
    manifest.value = await loadFontManifest()
  }
})
onBeforeUnmount(() => {
  if (hoverTimer) window.clearTimeout(hoverTimer)
  if (unlisten) unlisten()
})
</script>

<style scoped>
.cp-font-picker { position: relative; display: inline-block; max-width: 100%; }
.fp-trigger { display: flex; align-items: center; justify-content: space-between; gap: 12px; width: 300px; max-width: 100%; min-height: 44px; padding: 6px 12px; border: 1px solid var(--stroke, #d0d5dd); border-radius: 8px; background: var(--card, #fff); color: var(--text, #1f2937); cursor: pointer; text-align: left; }
.fp-trigger:hover { border-color: var(--theme-2, #4f7cff); }
.fp-current { display: flex; flex-direction: column; min-width: 0; }
.fp-current-name { font-size: 14px; font-weight: 600; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.fp-current-meta { font-size: 11px; color: var(--text-3, #8b93a1); margin-top: 2px; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.fp-caret { color: var(--text-3, #8b93a1); font-size: 12px; flex: none; }
.fp-backdrop { position: fixed; inset: 0; z-index: 10050; background: rgba(12, 16, 28, .45); display: flex; align-items: center; justify-content: center; padding: 24px; }
.fp-panel { width: min(920px, 96vw); height: min(760px, 92vh); display: flex; flex-direction: column; border-radius: 14px; background: var(--card, #fff); color: var(--text, #1f2937); border: 1px solid var(--stroke, #d0d5dd); box-shadow: 0 24px 80px rgba(0,0,0,.32); overflow: hidden; }
.fp-head { display: flex; justify-content: space-between; gap: 12px; padding: 18px 20px 12px; }
.fp-title { font-size: 18px; font-weight: 700; }
.fp-sub { margin-top: 4px; font-size: 12px; color: var(--text-3, #8b93a1); line-height: 1.5; }
.fp-close { flex: none; width: 30px; height: 30px; border-radius: 8px; border: 1px solid var(--stroke, #d0d5dd); background: transparent; color: var(--text-2, #596173); cursor: pointer; }
.fp-preview-card { margin: 0 20px 12px; padding: 12px 14px; border-radius: 10px; background: var(--hover, #f4f6fb); border: 1px solid var(--stroke-b, #e6e9f0); }
.fp-preview-input { width: 100%; border: 0; outline: 0; background: transparent; color: var(--text-3, #8b93a1); font-size: 12px; padding: 0 0 6px; }
.fp-preview-line { min-height: 42px; font-size: 26px; line-height: 1.45; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.fp-loading { font-size: 11px; color: var(--theme-2, #4f7cff); margin-top: 4px; }
.fp-controls { padding: 0 20px 10px; display: flex; flex-direction: column; gap: 8px; }
.fp-search { width: 100%; height: 34px; padding: 0 11px; border: 1px solid var(--stroke, #d0d5dd); border-radius: 8px; background: var(--card, #fff); color: var(--text, #1f2937); font-size: 13px; box-sizing: border-box; }
.fp-filters { display: flex; flex-wrap: wrap; gap: 6px; }
.fp-chip { border: 1px solid var(--stroke, #d0d5dd); border-radius: 999px; padding: 4px 11px; font-size: 12px; background: transparent; color: var(--text-2, #596173); cursor: pointer; }
.fp-chip.active { background: var(--theme-2, #4f7cff); border-color: var(--theme-2, #4f7cff); color: #fff; }
.fp-list { flex: 1; min-height: 0; overflow: auto; padding: 0 12px 10px; }
.fp-group-title { position: sticky; top: 0; z-index: 1; padding: 8px 8px 6px; font-size: 12px; font-weight: 700; color: var(--text-3, #8b93a1); background: var(--card, #fff); display: flex; justify-content: space-between; }
.fp-group-title span { font-weight: 400; opacity: .7; }
.fp-row { display: grid; grid-template-columns: minmax(170px, 1.1fr) minmax(140px, 1fr) minmax(160px, 1.2fr); align-items: center; gap: 10px; width: 100%; padding: 9px 10px; border: 1px solid transparent; border-radius: 8px; background: transparent; color: var(--text, #1f2937); cursor: pointer; text-align: left; }
.fp-row:hover { background: var(--hover, #f4f6fb); }
.fp-row.selected { border-color: var(--theme-2, #4f7cff); background: var(--hover-b, #eef4ff); }
.fp-row-main { min-width: 0; display: flex; flex-direction: column; gap: 2px; }
.fp-row-name { font-size: 14px; font-weight: 600; white-space: nowrap; overflow: hidden; text-overflow: ellipsis; }
.fp-row-en { font-size: 11px; color: var(--text-3, #8b93a1); white-space: nowrap; overflow: hidden; text-overflow: ellipsis; }
.fp-row-tags { display: flex; flex-wrap: wrap; gap: 4px; justify-content: flex-start; }
.fp-tag { font-size: 10px; padding: 1px 6px; border-radius: 999px; background: var(--hover, #f4f6fb); color: var(--text-3, #8b93a1); border: 1px solid var(--stroke-b, #e6e9f0); }
.fp-tag-self { color: #0a7c53; border-color: #9ad8bd; background: #edfaf4; }
.fp-tag-derived { color: #6b4bb3; border-color: #cabaf0; background: #f5f0ff; }
.fp-tag-default { color: #1d5fd6; border-color: #b6ccfb; background: #eef4ff; }
.fp-tag-warn { color: #9a5b00; border-color: #efd09c; background: #fff7e8; }
.fp-row-sample { font-size: 14px; white-space: nowrap; overflow: hidden; text-overflow: ellipsis; color: var(--text-2, #596173); }
.fp-empty { padding: 34px 16px; text-align: center; color: var(--text-3, #8b93a1); font-size: 13px; }
.fp-foot { padding: 10px 20px 14px; border-top: 1px solid var(--stroke-b, #e6e9f0); font-size: 11.5px; color: var(--text-3, #8b93a1); line-height: 1.6; }
@media (max-width: 720px) {
  .fp-backdrop { padding: 8px; }
  .fp-panel { width: 100%; height: 94vh; }
  .fp-row { grid-template-columns: 1fr; gap: 4px; }
  .fp-row-sample { display: none; }
}
</style>