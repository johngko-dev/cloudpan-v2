<template>
  <!-- A8：原生 Popover API（manual）—— 顶层堆叠（不再与窗口 z-index 竞争），
       开合仍由 store 掌控（auto 的 light-dismiss 会把右键手势自己的 pointerup 误判为外部点击）。
       外部点击关闭 = 本组件 document mousedown 监听；Esc = onKey；样式动画走 @starting-style -->
  <div class="ctx-menu" ref="menuEl" role="menu" tabindex="-1" popover="manual" v-if="store.visible"
    :class="{ 'ctx-fallback': fallback }"
    :style="{ left: x + 'px', top: y + 'px' }"
    @click.stop @mousedown.stop @contextmenu.prevent @keydown="onKey" @toggle="onToggle">
    <template v-for="(item, i) in store.items" :key="i">
      <div v-if="item.separator" class="ctx-sep" role="separator"></div>
      <div v-else class="ctx-item" role="menuitem" tabindex="-1" :data-menu-index="i"
        :aria-disabled="item.disabled ? 'true' : undefined"
        :aria-haspopup="item.children?.length ? 'menu' : undefined"
        :class="{ danger: item.danger, disabled: item.disabled, 'has-sub': !!item.children?.length }"
        @mouseenter="openSub(i)" @click="activate(item, i)">
        <span class="ci-ico"><AppIcon v-if="item.icon" :name="item.icon" :size="16" /></span>
        <span class="ci-label">{{ item.checked ? '✓ ' : '' }}{{ item.label }}</span>
        <span v-if="item.children?.length" class="ci-arrow"><AppIcon name="fwd" :size="10" /></span>
        <Teleport to="body">
          <div v-if="item.children?.length && hovered === i" :ref="setSubEl" class="ctx-menu ctx-sub"
            popover="manual" :style="subStyle" role="menu" @wheel.stop @click.stop @mousedown.stop @contextmenu.prevent>
            <template v-for="(c, j) in item.children" :key="j">
              <div v-if="c.separator" class="ctx-sep" role="separator"></div>
              <div v-else class="ctx-item" role="menuitem" tabindex="-1"
                :aria-disabled="c.disabled ? 'true' : undefined"
                :class="{ danger: c.danger, disabled: c.disabled }" @click="runSub(c)">
                <span class="ci-ico"><AppIcon v-if="c.icon" :name="c.icon" :size="16" /></span>
                <span class="ci-label">{{ c.checked ? '✓ ' : '' }}{{ c.label }}</span>
              </div>
            </template>
          </div>
        </Teleport>
      </div>
    </template>
  </div>
</template>

<script setup lang="ts">
import { ref, computed, watch, nextTick, onMounted, onBeforeUnmount, type ComponentPublicInstance } from 'vue'
import { useContextMenu, type MenuItem } from '../stores/ui'
import AppIcon from '../components/AppIcon.vue'
import { computeSubmenuLayout } from './contextMenuPosition'

const store = useContextMenu()
const hovered = ref(-1)
const menuEl = ref<HTMLElement | null>(null)
const subEl = ref<HTMLElement | null>(null)
const subStyle = ref<Record<string, string>>({})

function setSubEl(el: Element | ComponentPublicInstance | null) {
  subEl.value = el instanceof HTMLElement ? el : null
  if (!el) subStyle.value = {}
}
// 极少数场景 showPopover 会因缺少 transient activation 被拒（NotAllowedError）：
// 退回普通 fixed 渲染（v-if 还在），功能不受影响
const fallback = ref(false)
const x = computed(() => Math.min(store.x, window.innerWidth - 230))
const y = computed(() => Math.min(store.y, window.innerHeight - store.items.length * 34 - 20))

watch(() => store.visible, async v => {
  hovered.value = -1
  subStyle.value = {}
  if (v) {
    fallback.value = false
    await nextTick()
    try { menuEl.value?.showPopover() } catch { fallback.value = true }
    // 无障碍：显示后把焦点移进菜单，方向键/Enter/Esc 才能生效
    menuEl.value?.focus()
  } else {
    menuEl.value?.hidePopover()
  }
})

// 子菜单按视口自适应：作为独立 popover 挂到顶层，避免被父菜单裁剪；
// 右侧空间不足翻到左侧，底部不足上移，超高时限高并允许滚轮/触控滚动
function positionSubmenu() {
  const sub = subEl.value
  if (!sub || hovered.value < 0) return
  const itemEl = menuEl.value?.querySelector(`:scope > .ctx-item[data-menu-index="${hovered.value}"]`) as HTMLElement | null
  if (!itemEl) return
  if (!sub.matches(':popover-open')) {
    try { sub.showPopover() } catch { /* ignore */ }
  }
  sub.style.maxHeight = 'none'
  const itemRect = itemEl.getBoundingClientRect()
  const layout = computeSubmenuLayout(
    { left: itemRect.left, top: itemRect.top, right: itemRect.right, bottom: itemRect.bottom },
    { width: sub.offsetWidth, height: sub.offsetHeight },
    { width: window.innerWidth, height: window.innerHeight },
  )
  subStyle.value = {
    left: `${layout.left}px`,
    top: `${layout.top}px`,
    maxHeight: `${layout.maxHeight}px`,
  }
}

watch(hovered, async () => {
  subStyle.value = {}
  if (hovered.value < 0) return
  await nextTick()
  positionSubmenu()
})

function openSub(i: number) {
  hovered.value = i
}

// 浏览器 light-dismiss / Esc 关闭 → 同步 store，避免 visible 悬空
function onToggle(e: Event) {
  if ((e as Event & { newState?: string }).newState !== 'open') store.hide()
}

// 可交互项（跳过分隔线与禁用项）在 store.items 中的下标
function selectableIndexes(): number[] {
  return store.items.map((it, i) => ({ it, i }))
    .filter(o => !o.it.separator && !o.it.disabled)
    .map(o => o.i)
}

// 键盘导航：↑/↓ 移动、Home/End 首尾、Enter 触发、Esc 关闭（role=menu 的标准交互）
function onKey(e: KeyboardEvent) {
  if (e.key === 'Escape') { e.preventDefault(); store.hide(); return }
  const idxs = selectableIndexes()
  if (!idxs.length) return
  const cur = idxs.indexOf(hovered.value)
  switch (e.key) {
    case 'ArrowDown':
      e.preventDefault()
      hovered.value = cur < 0 ? idxs[0] : idxs[(cur + 1) % idxs.length]
      break
    case 'ArrowUp':
      e.preventDefault()
      hovered.value = cur < 0 ? idxs[idxs.length - 1] : idxs[(cur - 1 + idxs.length) % idxs.length]
      break
    case 'Home':
      e.preventDefault(); hovered.value = idxs[0]
      break
    case 'End':
      e.preventDefault(); hovered.value = idxs[idxs.length - 1]
      break
    case 'Enter': {
      e.preventDefault()
      const it = store.items[hovered.value]
      if (it) activate(it, hovered.value)
      break
    }
    default:
      break
  }
}

function activate(item: MenuItem, i: number) {
  if (item.disabled) return // 禁用项不可点（与 Windows 一致）
  if (item.children?.length) { openSub(i); return } // 父项展开子菜单
  run(item)
}
function run(item: MenuItem) {
  if (item.disabled) return // 禁用项不可点（与 Windows 一致）
  if (item.children?.length) return // 父项仅展开子菜单（悬停展开）
  store.hide()
  item.onClick?.()
}
function runSub(c: MenuItem) {
  if (c.disabled) return
  store.hide()
  hovered.value = -1
  c.onClick?.()
}

function onResize() { if (store.visible && hovered.value >= 0) positionSubmenu() }
function onDown(e: MouseEvent) {
  if (subEl.value && e.target instanceof Node && subEl.value.contains(e.target)) return
  store.hide()
}
onMounted(() => {
  document.addEventListener('mousedown', onDown)
  window.addEventListener('resize', onResize)
})
onBeforeUnmount(() => {
  document.removeEventListener('mousedown', onDown)
  window.removeEventListener('resize', onResize)
})
</script>