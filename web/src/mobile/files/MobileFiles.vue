<template>
  <div class="mf-root">
    <!-- 顶栏 -->
    <header class="mf-top">
      <button class="mf-iconbtn" title="返回" @click="topBack">‹</button>
      <template v-if="view === 'home'">
        <h1>文件</h1>
        <button class="mf-iconbtn" title="刷新" @click="refreshHome">⟳</button>
      </template>
      <template v-else>
        <div class="mf-top-title">
          <b>{{ selectionMode ? `已选 ${selected.length} 项` : (path === '/' ? policyName(policyId || 0) : pathName(path)) }}</b>
          <span>{{ selectionMode ? '点击条目光标继续选择' : `${policyName(policyId || 0)} · ${path}` }}</span>
        </div>
        <button v-if="selectionMode" class="mf-iconbtn text" @click="toggleSelectAll">{{ allSelected ? '取消全选' : '全选' }}</button>
        <button v-else class="mf-iconbtn" title="刷新" @click="loadDir(true)">⟳</button>
      </template>
    </header>

    <!-- 首页 -->
    <template v-if="view === 'home'">
      <div class="mf-scroll" ref="homeScrollEl">
        <div class="mf-hero">
          <h1>我的文件</h1>
          <p>{{ greet }}，{{ session.user?.nickname || session.user?.username || '你好' }}</p>
        </div>
        <div class="mf-searchbar">
          <AppIcon name="search" :size="17" />
          <input v-model="homeQuery" type="search" placeholder="搜索全部存储里的文件" enterkeyhint="search" />
          <button v-if="homeQuery" class="clear" @click="homeQuery = ''">×</button>
        </div>

        <template v-if="homeQuery.trim()">
          <div class="mf-section-title">搜索结果 <span v-if="homeSearching">搜索中…</span></div>
          <div v-if="homeSearchError" class="mf-error">{{ homeSearchError }} <button @click="runHomeSearch">重试</button></div>
          <div v-else-if="!homeSearching && homeHits && !homeHits.length" class="mf-empty">
            <div class="mf-empty-ico"><AppIcon name="search" :size="28" /></div>
            <b>没有找到「{{ homeQuery.trim() }}」</b>
            换个关键词试试，支持按文件名搜索。
          </div>
          <div v-else class="mf-list">
            <div v-for="hit in homeHits || []" :key="hit.policyId + ':' + hit.path" class="mf-row-wrap">
              <div class="mf-row">
                <button class="mf-row-main" @click="openHit(hit)">
                  <span class="mf-tile" :style="tileStyle(hit)"><AppIcon v-if="hit.isDir" name="folder" :size="25" /><span v-else class="glyph">{{ fileGlyph(hit) }}</span></span>
                  <span class="mf-row-info"><b>{{ hit.name }}</b><span>{{ hit.policyName }} · {{ hit.isDir ? '文件夹' : formatBytes(hit.size) }}</span></span>
                </button>
                <span class="mf-row-chev">›</span>
              </div>
            </div>
          </div>
        </template>

        <template v-else>
          <div class="mf-shortcuts">
            <button v-if="tasksAllowed" class="mf-shortcut" @click="openTransfers">
              <span class="mf-shortcut-ico"><AppIcon name="upload" :size="23" /></span>传输
              <em v-if="transfer.activeCount + transfer.errorCount">{{ transfer.activeCount + transfer.errorCount }}</em>
            </button>
            <button class="mf-shortcut" @click="openShortcut('recycle')">
              <span class="mf-shortcut-ico"><AppIcon name="recycle" :size="23" /></span>回收站
            </button>
            <button v-if="tasksAllowed" class="mf-shortcut" @click="openShortcut('tasks')">
              <span class="mf-shortcut-ico"><AppIcon name="download" :size="23" /></span>任务
            </button>
            <button class="mf-shortcut" @click="openShortcut('settings')">
              <span class="mf-shortcut-ico"><AppIcon name="settings" :size="23" /></span>设置
            </button>
          </div>

          <div class="mf-section-title">存储位置 <span v-if="policies.length">{{ policies.length }} 个</span></div>
          <div v-if="loadingHome && !policies.length" class="mf-list">
            <div v-for="i in 2" :key="i" class="mf-skeleton"><div class="mf-skel-box"></div><div class="mf-skel-lines"><div class="mf-skel-line"></div><div class="mf-skel-line short"></div></div></div>
          </div>
          <div v-else-if="homeError" class="mf-error">{{ homeError }} <button @click="refreshHome">重试</button></div>
          <div v-else-if="!policies.length" class="mf-empty">
            <div class="mf-empty-ico"><AppIcon name="explorer" :size="30" /></div>
            <b>还没有可用的存储</b>请先在电脑端管理后台添加存储空间。
          </div>
          <div v-else class="mf-storage-list">
            <button v-for="p in policies" :key="p.id" class="mf-storage" @click="openPolicy(p)">
              <span class="mf-storage-ico" :class="policyKind(p)"><AppIcon :name="policyKind(p) === 'local' ? 'explorer' : 'folder'" :size="24" /></span>
              <span class="mf-storage-main">
                <span class="mf-storage-name">{{ p.name }} <span v-if="p.letter">{{ p.letter }}</span></span>
                <span class="mf-storage-meta">{{ storageMeta(p) }}</span>
                <span class="mf-bar"><i :style="{ width: storagePct(p) + '%' }"></i></span>
              </span>
              <span class="mf-storage-arrow">›</span>
            </button>
          </div>

          <template v-if="recent.length">
            <div class="mf-section-title">最近访问 <button @click="loadHome(true)">刷新</button></div>
            <div class="mf-recent-row">
              <button v-for="r in recent.slice(0, 10)" :key="r.id" class="mf-recent-card" @click="openRecent(r)">
                <span class="tile" :style="recentTileStyle(r)"><AppIcon v-if="r.isDir" name="folder" :size="21" /><span v-else class="glyph">{{ fileGlyph({ name: r.name, isDir: false, ext: '' } as any) }}</span></span>
                <b>{{ r.name }}</b><span>{{ policyName(r.policyId) }}</span>
              </button>
            </div>
          </template>

          <template v-if="stars.length">
            <div class="mf-section-title">收藏 <span>{{ stars.length }} 项</span></div>
            <div class="mf-recent-row">
              <button v-for="st in stars.slice(0, 10)" :key="st.id" class="mf-recent-card" @click="openStar(st)">
                <span class="tile" :style="recentTileStyle(st)"><AppIcon v-if="st.isDir" name="folder" :size="21" /><span v-else class="glyph">{{ fileGlyph({ name: st.name, isDir: false, ext: '' } as any) }}</span></span>
                <b>{{ st.name }}</b><span>{{ policyName(st.policyId) }}</span>
              </button>
            </div>
          </template>
        </template>
      </div>
    </template>

    <!-- 目录浏览 -->
    <template v-else>
      <nav v-if="!selectionMode" class="mf-crumbs" aria-label="当前位置">
        <template v-for="(c, i) in crumbs" :key="c.path">
          <span v-if="i > 0" class="mf-crumb-sep">›</span>
          <button class="mf-crumb" @click="navigateTo(policyId!, c.path)">{{ c.name }}</button>
        </template>
      </nav>
      <div class="mf-dir-tools">
        <div class="mf-searchbar">
          <AppIcon name="search" :size="16" />
          <input v-model="query" type="search" :placeholder="`在「${path === '/' ? policyName(policyId || 0) : pathName(path)}」中搜索`" enterkeyhint="search" />
          <button v-if="query" class="clear" @click="query = ''">×</button>
        </div>
        <button class="mf-iconbtn" title="新建" @click="newFolderOpen = true; newFolderName = ''; newFolderError = ''">＋</button>
      </div>

      <div class="mf-scroll" ref="scrollEl">
        <template v-if="query.trim()">
          <div class="mf-dir-meta">
            <span>{{ searchLoading ? '正在搜索…' : `找到 ${searchResults?.length || 0} 项` }}</span>
            <button @click="query = ''">清除搜索</button>
          </div>
          <div v-if="searchError" class="mf-error">{{ searchError }} <button @click="runSearch">重试</button></div>
          <div v-else-if="searchLoading" class="mf-list">
            <div v-for="i in 3" :key="i" class="mf-skeleton"><div class="mf-skel-box"></div><div class="mf-skel-lines"><div class="mf-skel-line"></div><div class="mf-skel-line short"></div></div></div>
          </div>
          <div v-else-if="!searchResults?.length" class="mf-empty">
            <div class="mf-empty-ico"><AppIcon name="search" :size="28" /></div>
            <b>当前目录下没有找到结果</b>可以返回首页搜索全部存储。
          </div>
          <div v-else class="mf-list">
            <div v-for="it in searchResults || []" :key="it.path" class="mf-row-wrap">
              <div class="mf-row" :class="{ selected: selected.includes(it.path) }">
                <span v-if="selectionMode" class="mf-check" :class="{ on: selected.includes(it.path) }">✓</span>
                <button class="mf-row-main" @click="rowTap(it)">
                  <span class="mf-tile" :style="tileStyle(it)"><AppIcon v-if="it.isDir" name="folder" :size="25" /><span v-else class="glyph">{{ fileGlyph(it) }}</span></span>
                  <span class="mf-row-info"><b>{{ it.name }}</b><span>{{ rowMeta(it) }}</span></span>
                </button>
                <button class="mf-row-more" title="操作" @click="openSheet(it)">···</button>
              </div>
            </div>
          </div>
        </template>

        <template v-else>
          <div class="mf-dir-meta">
            <span>{{ dirLoading ? '正在加载…' : `${items.length} 项 · ${canUpload ? '可上传' : '只读'}` }}</span>
            <button v-if="canUpload" @click="startUpload('files')">上传文件</button>
          </div>
          <div v-if="dirError" class="mf-error">{{ dirError }} <button @click="loadDir(true)">重试</button></div>
          <div v-if="dirLoading && !items.length" class="mf-list">
            <div v-for="i in 6" :key="i" class="mf-skeleton"><div class="mf-skel-box"></div><div class="mf-skel-lines"><div class="mf-skel-line"></div><div class="mf-skel-line short"></div></div></div>
          </div>
          <div v-else-if="!dirLoading && !dirError && !items.length" class="mf-empty">
            <div class="mf-empty-ico"><AppIcon name="folder" :size="30" /></div>
            <b>这里还是空的</b>
            上传文件、从相册选择，或新建一个文件夹开始整理。
            <div style="display:flex;gap:8px;margin-top:8px">
              <button v-if="canUpload" @click="startUpload('files')">上传文件</button>
              <button style="background:var(--mf-panel);color:var(--mf-accent);border:1px solid var(--mf-line)" @click="newFolderOpen = true; newFolderName = ''; newFolderError = ''">新建文件夹</button>
            </div>
          </div>
          <div v-else class="mf-list">
            <div v-for="it in sortedItems" :key="it.path" class="mf-row-wrap">
              <div
                class="mf-row"
                :class="{ selected: selected.includes(it.path) }"
                @pointerdown="rowDown($event, it)"
                @pointermove="rowMove"
                @pointerup="rowUp"
                @pointercancel="rowUp"
                @contextmenu.prevent="openSheet(it)"
              >
                <span v-if="selectionMode" class="mf-check" :class="{ on: selected.includes(it.path) }" @click.stop="toggleSelect(it)">✓</span>
                <button class="mf-row-main" @click="rowTap(it)">
                  <span class="mf-tile" :style="tileStyle(it)">
                    <img v-if="showThumb(it) && !thumbErr.has(it.path)" :src="fsApi.thumbUrl(policyId!, it.path)" :alt="it.name" loading="lazy" decoding="async" @error="thumbErr.add(it.path)" />
                    <AppIcon v-else-if="it.isDir" name="folder" :size="25" />
                    <span v-else class="glyph">{{ fileGlyph(it) }}</span>
                  </span>
                  <span class="mf-row-info"><b>{{ it.name }}</b><span>{{ rowMeta(it) }}</span></span>
                </button>
                <button class="mf-row-more" title="更多操作" @click.stop="openSheet(it)">{{ selectionMode ? (selected.includes(it.path) ? '−' : '＋') : '···' }}</button>
              </div>
            </div>
          </div>
        </template>
      </div>

      <!-- 悬浮上传与多选栏 -->
      <button v-if="!selectionMode && canUpload && !query.trim()" class="mf-fab" title="上传" @click="openUploadSheet">＋</button>
      <button v-if="tasksAllowed && uploadTask && !selectionMode && !query.trim()" class="mf-upload-pill" @click="openTransfers">
        <span class="ring"></span>
        <span class="txt"><b>{{ uploadTask.name }}</b><small>{{ uploadTaskLabel(uploadTask) }} · {{ Math.round(uploadTask.progress || 0) }}%</small></span>
        <span style="color:var(--mf-muted);font-size:18px">›</span>
      </button>
      <div v-if="selectionMode" class="mf-selbar">
        <button :disabled="!canUpload && false" @click="downloadSelected"><span class="ico">↓</span>下载</button>
        <button :disabled="!canUpload" @click="selectedAction('move')"><span class="ico">⇄</span>移动</button>
        <button :disabled="!canUpload" @click="selectedAction('copy')"><span class="ico">⧉</span>复制</button>
        <button :disabled="selected.length !== 1" @click="shareSelected"><span class="ico">↗</span>分享</button>
        <button class="danger" @click="askDeleteSelected"><span class="ico">⌫</span>删除</button>
      </div>
    </template>

    <!-- 隐藏文件选择器 -->
    <input ref="fileInput" type="file" multiple hidden @change="onPicked" />
    <input ref="mediaInput" type="file" accept="image/*,video/*" multiple hidden @change="onPicked" />
    <input ref="cameraInput" type="file" accept="image/*" capture="environment" hidden @change="onPicked" />
    <input ref="dirInput" type="file" webkitdirectory multiple hidden @change="onPicked" />

    <!-- 上传方式选择 -->
    <div v-if="uploadSheetOpen" class="mf-mask" @click.self="uploadSheetOpen = false">
      <section class="mf-sheet">
        <div class="mf-sheet-handle"></div>
        <div class="mf-sheet-title">上传到「{{ path === '/' ? policyName(policyId || 0) : pathName(path) }}」</div>
        <div class="mf-sheet-list">
          <button class="mf-sheet-item" @click="pickUpload('files')"><span class="si-ico">⬆</span><span class="si-txt">上传文件<small>从手机文件中选择，可一次选多个</small></span></button>
          <button class="mf-sheet-item" @click="pickUpload('media')"><span class="si-ico">▣</span><span class="si-txt">从相册选择<small>图片与视频</small></span></button>
          <button class="mf-sheet-item" @click="pickUpload('camera')"><span class="si-ico">◉</span><span class="si-txt">拍照上传<small>调用后置摄像头，拍完直接上传</small></span></button>
          <button class="mf-sheet-item" @click="pickUpload('folder')"><span class="si-ico">▤</span><span class="si-txt">上传文件夹<small>保留目录结构（浏览器支持时）</small></span></button>
        </div>
        <button class="mf-sheet-btn secondary" @click="uploadSheetOpen = false">取消</button>
      </section>
    </div>

    <!-- 单条目操作 -->
    <div v-if="sheetItem" class="mf-mask" @click.self="sheetItem = null">
      <section class="mf-sheet">
        <div class="mf-sheet-handle"></div>
        <div class="mf-sheet-title">{{ sheetItem.name }}</div>
        <div class="mf-sheet-sub">{{ rowMeta(sheetItem) }}</div>
        <div class="mf-sheet-list">
          <button class="mf-sheet-item" @click="sheetOpen()"><span class="si-ico">{{ sheetItem.isDir ? '▤' : '◉' }}</span><span class="si-txt">{{ sheetItem.isDir ? '打开文件夹' : '预览 / 打开' }}</span></button>
          <button class="mf-sheet-item" @click="sheetShare()"><span class="si-ico">↗</span><span class="si-txt">分享</span></button>
          <button class="mf-sheet-item" @click="sheetDownload()"><span class="si-ico">↓</span><span class="si-txt">下载<small>{{ sheetItem.isDir ? '打包为 ZIP 下载' : '下载原文件' }}</small></span></button>
          <button class="mf-sheet-item" :disabled="!canUpload" @click="sheetRename()"><span class="si-ico">✎</span><span class="si-txt">重命名</span></button>
          <button class="mf-sheet-item" :disabled="!canUpload" @click="sheetDest('move')"><span class="si-ico">⇄</span><span class="si-txt">移动到…</span></button>
          <button class="mf-sheet-item" :disabled="!canUpload" @click="sheetDest('copy')"><span class="si-ico">⧉</span><span class="si-txt">复制到…</span></button>
          <button class="mf-sheet-item" :disabled="!canUpload" @click="sheetSelect()"><span class="si-ico">✓</span><span class="si-txt">进入多选</span></button>
          <button class="mf-sheet-item" @click="sheetProps()"><span class="si-ico">ⓘ</span><span class="si-txt">属性</span></button>
          <button class="mf-sheet-item danger" :disabled="!canUpload" @click="sheetDelete()"><span class="si-ico">⌫</span><span class="si-txt">删除<small>移入回收站，可在回收站恢复</small></span></button>
        </div>
        <button class="mf-sheet-btn secondary" @click="sheetItem = null">取消</button>
      </section>
    </div>

    <!-- 新建文件夹 -->
    <div v-if="newFolderOpen" class="mf-mask" @click.self="newFolderOpen = false">
      <section class="mf-sheet">
        <div class="mf-sheet-handle"></div>
        <div class="mf-sheet-title">新建文件夹</div>
        <div class="mf-sheet-sub">位置：{{ policyName(policyId || 0) }} {{ path }}</div>
        <input ref="newFolderInput" v-model="newFolderName" class="mf-sheet-input" maxlength="120" placeholder="文件夹名称" enterkeyhint="done" @keydown.enter="execMkdir" />
        <div v-if="newFolderError" class="mf-error" style="margin-top:8px">{{ newFolderError }}</div>
        <div class="mf-sheet-row">
          <button class="mf-sheet-btn secondary" @click="newFolderOpen = false">取消</button>
          <button class="mf-sheet-btn" :disabled="!newFolderName.trim() || newFolderBusy" @click="execMkdir">{{ newFolderBusy ? '创建中…' : '创建' }}</button>
        </div>
      </section>
    </div>

    <!-- 重命名 -->
    <div v-if="renameState" class="mf-mask" @click.self="renameState = null">
      <section class="mf-sheet">
        <div class="mf-sheet-handle"></div>
        <div class="mf-sheet-title">重命名</div>
        <input v-model="renameState.name" class="mf-sheet-input" maxlength="200" placeholder="新名称" enterkeyhint="done" @keydown.enter="execRename" />
        <div v-if="renameState.error" class="mf-error" style="margin-top:8px">{{ renameState.error }}</div>
        <div class="mf-sheet-row">
          <button class="mf-sheet-btn secondary" @click="renameState = null">取消</button>
          <button class="mf-sheet-btn" :disabled="!renameState.name.trim() || renameState.busy" @click="execRename">{{ renameState.busy ? '保存中…' : '保存' }}</button>
        </div>
      </section>
    </div>

    <!-- 删除确认 -->
    <div v-if="deleteState" class="mf-mask" @click.self="deleteState = null" style="z-index:1100">
      <section class="mf-sheet">
        <div class="mf-sheet-handle"></div>
        <div class="mf-sheet-title">移入回收站？</div>
        <div class="mf-sheet-sub">{{ deleteTitle }}</div>
        <div v-if="deleteState.error" class="mf-error">{{ deleteState.error }}</div>
        <div class="mf-sheet-row">
          <button class="mf-sheet-btn secondary" @click="deleteState = null">取消</button>
          <button class="mf-sheet-btn danger" :disabled="deleteState.busy" @click="execDelete">{{ deleteState.busy ? '处理中…' : '移入回收站' }}</button>
        </div>
      </section>
    </div>

    <!-- 属性 -->
    <div v-if="propsState" class="mf-mask" @click.self="propsState = null">
      <section class="mf-sheet">
        <div class="mf-sheet-handle"></div>
        <div class="mf-sheet-title">{{ propsState.item.name }}</div>
        <div class="mf-sheet-sub">属性</div>
        <div v-if="propsState.loading" class="mf-empty" style="padding:22px 0">正在读取属性…</div>
        <div v-else-if="propsState.error" class="mf-error">{{ propsState.error }}</div>
        <div v-else-if="propsState.data" class="mf-props">
          <div class="mf-prop"><span>名称</span><b>{{ propsState.data.entry.name }}</b></div>
          <div class="mf-prop"><span>类型</span><b>{{ propsState.data.entry.isDir ? '文件夹' : kindMeta(kindOf(propsState.data.entry)).label }}</b></div>
          <div class="mf-prop"><span>位置</span><b>{{ propsState.data.path }}</b></div>
          <div v-if="propsState.data.entry.isDir" class="mf-prop"><span>包含</span><b>{{ propsState.data.count }} 个文件，{{ propsState.data.dirCount }} 个文件夹</b></div>
          <div class="mf-prop"><span>大小</span><b>{{ formatBytes(propsState.data.size) }}（{{ propsState.data.size.toLocaleString() }} 字节）</b></div>
          <div v-if="propsState.data.entry.modTime" class="mf-prop"><span>修改时间</span><b>{{ formatTime(propsState.data.entry.modTime) }}</b></div>
          <div v-if="propsState.data.sha256" class="mf-prop"><span>SHA-256</span><b>{{ propsState.data.sha256 }}</b></div>
          <div v-if="propsState.data.sha256Note" class="mf-prop"><span>校验说明</span><b>{{ propsState.data.sha256Note }}</b></div>
        </div>
        <button class="mf-sheet-btn secondary" style="margin-top:12px" @click="propsState = null">关闭</button>
      </section>
    </div>

    <!-- 分享 -->
    <div v-if="shareState" class="mf-mask" @click.self="shareState = null">
      <section class="mf-sheet">
        <div class="mf-sheet-handle"></div>
        <div class="mf-sheet-title">分享「{{ shareState.item.name }}」</div>
        <template v-if="!shareState.result">
          <div class="mf-sheet-sub">生成链接后，拥有链接的人可在浏览器中访问（需遵守站点登录与分享设置）。</div>
          <div style="margin-top:10px;font-size:12px;color:var(--mf-muted)">有效期</div>
          <div class="mf-options">
            <button v-for="o in expireOptions" :key="o.days" class="mf-option" :class="{ on: shareState.expireDays === o.days }" @click="shareState.expireDays = o.days">{{ o.label }}</button>
          </div>
          <input v-model="shareState.password" class="mf-sheet-input" maxlength="32" placeholder="访问密码（可选）" autocomplete="off" />
          <div class="mf-options" style="margin-top:12px">
            <button class="mf-option" :class="{ on: shareState.allowDownload }" @click="shareState.allowDownload = !shareState.allowDownload">{{ shareState.allowDownload ? '✓ ' : '' }}允许下载</button>
            <button class="mf-option" :class="{ on: shareState.previewEnabled }" @click="shareState.previewEnabled = !shareState.previewEnabled">{{ shareState.previewEnabled ? '✓ ' : '' }}允许在线预览</button>
          </div>
          <div v-if="shareState.error" class="mf-error" style="margin-top:8px">{{ shareState.error }}</div>
          <div class="mf-sheet-row" style="margin-top:14px">
            <button class="mf-sheet-btn secondary" @click="shareState = null">取消</button>
            <button class="mf-sheet-btn" :disabled="shareState.busy" @click="createShare">{{ shareState.busy ? '生成中…' : '创建分享链接' }}</button>
          </div>
        </template>
        <template v-else>
          <div class="mf-share-link">{{ shareLink }}</div>
          <div v-if="shareState.password" class="mf-sheet-sub" style="padding-left:0">访问密码：{{ shareState.password }}</div>
          <button class="mf-sheet-btn" style="margin-top:12px" @click="copyText(shareLink)">复制链接</button>
          <button class="mf-sheet-btn secondary" @click="shareState = null">完成</button>
        </template>
      </section>
    </div>

    <!-- 目标文件夹选择（移动 / 复制） -->
    <div v-if="destState" class="mf-dest">
      <header class="mf-top">
        <button class="mf-iconbtn" title="返回" @click="destBack">‹</button>
        <div class="mf-top-title">
          <b>{{ destState.mode === 'move' ? '移动到…' : '复制到…' }}</b>
          <span>{{ destState.items.length }} 项 · {{ policyName(destState.destPolicyId) }} {{ destState.destPath }}</span>
        </div>
      </header>
      <div v-if="policies.length > 1" style="padding:0 14px 8px;flex:none">
        <select :value="destState.destPolicyId" style="width:100%;height:38px;border-radius:12px;border:1px solid var(--mf-line);background:var(--mf-panel);color:var(--mf-ink);padding:0 10px;font:inherit;font-size:13px" @change="destSwitchPolicy">
          <option v-for="p in policies" :key="p.id" :value="p.id">{{ p.name }}{{ p.letter ? ' (' + p.letter + ')' : '' }}</option>
        </select>
      </div>
      <div class="mf-dest-path">目标位置：{{ destState.destPath }}</div>
      <div class="mf-scroll">
        <div v-if="destState.error" class="mf-error">{{ destState.error }}</div>
        <div v-if="destState.loading" class="mf-list">
          <div v-for="i in 4" :key="i" class="mf-skeleton"><div class="mf-skel-box"></div><div class="mf-skel-lines"><div class="mf-skel-line"></div><div class="mf-skel-line short"></div></div></div>
        </div>
        <div v-else-if="!destState.dirs.length" class="mf-empty" style="padding:30px 16px">
          <div class="mf-empty-ico"><AppIcon name="folder" :size="28" /></div>
          <b>当前目录没有子文件夹</b>可以直接把文件{{ destState.mode === 'move' ? '移动' : '复制' }}到这里。
        </div>
        <div v-else class="mf-list">
          <div v-for="d in destState.dirs" :key="d.path" class="mf-row">
            <button class="mf-row-main" @click="destEnter(d)">
              <span class="mf-tile" style="background:linear-gradient(145deg,#ffd76e,#f0a22e);color:#7a4b00"><AppIcon name="folder" :size="25" /></span>
              <span class="mf-row-info"><b>{{ d.name }}</b><span>文件夹</span></span>
            </button>
            <span class="mf-row-chev">›</span>
          </div>
        </div>
      </div>
      <div class="mf-dest-foot">
        <button class="mf-sheet-btn" :disabled="destState.busy || destState.loading" @click="execDest">{{ destState.busy ? '处理中…' : (destState.mode === 'move' ? '移动到这里' : '复制到这里') }}</button>
      </div>
    </div>

    <!-- 全屏预览 -->
    <MobilePreview
      v-if="previewState"
      :policy-id="previewState.policyId"
      :item="previewState.item"
      :siblings="previewState.siblings"
      :policy-name="policyName(previewState.policyId)"
      @close="previewState = null"
      @share="onPreviewShare"
      @delete="onPreviewDelete"
    />

    <div v-if="toastMsg" class="mf-toast">{{ toastMsg }}</div>
  </div>
</template>

<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, onMounted, reactive, ref, watch } from 'vue'
import AppIcon from '../../components/AppIcon.vue'
import MobilePreview from './MobilePreview.vue'
import { downloadUrl, fsApi, shareApi, type FileItem, type FileProps, type Policy, type RecentItem, type SearchHit, type ShareCreated, type StarItem } from '../../api/modules'
import { useSession } from '../../stores/session'
import { useAppState } from '../../stores/appstate'
import { useTransfer, type TransferTask } from '../../stores/transfer'
import { useFileOps } from '../../stores/fileOps'
import { useWindows } from '../../stores/windows'
import { fileGlyph, formatBytes, formatTime, joinPath, kindMeta, kindOf, parentPath, pathName } from './fileKinds'

const props = defineProps<{ winId?: string; props?: { policyId?: number; path?: string } }>()
const emit = defineEmits<{ (e: 'back'): void }>()

const session = useSession()
const appstate = useAppState()
const tasksAllowed = computed(() => appstate.isAvailable('tasks'))
const transfer = useTransfer()
const windows = useWindows()
const fileOps = useFileOps()
watch(fileOps.finishedTick, () => { if (policyId.value !== null) void loadDir(false); else void loadHome(false, true) })

const policyId = ref<number | null>(props.props?.policyId && props.props.policyId > 0 ? props.props.policyId : null)
const path = ref<string>(props.props?.policyId && props.props.policyId > 0 ? (props.props.path || '/') : '/')
const view = computed(() => policyId.value === null ? 'home' : 'dir')

const homeScrollEl = ref<HTMLElement | null>(null)
const scrollEl = ref<HTMLElement | null>(null)
const newFolderInput = ref<HTMLInputElement | null>(null)

const greet = (() => { const h = new Date().getHours(); return h < 6 ? '夜深了' : h < 11 ? '早上好' : h < 14 ? '中午好' : h < 18 ? '下午好' : '晚上好' })()

// ---------- 轻提示 ----------
const toastMsg = ref('')
let toastTimer = 0
function toast(msg: string) {
  toastMsg.value = msg
  if (toastTimer) window.clearTimeout(toastTimer)
  toastTimer = window.setTimeout(() => { toastMsg.value = '' }, 2400)
}

// ---------- 首页 ----------
const policies = ref<Policy[]>([])
const recent = ref<RecentItem[]>([])
const stars = ref<StarItem[]>([])
const loadingHome = ref(false)
const homeError = ref('')
const homeQuery = ref('')
const homeHits = ref<SearchHit[] | null>(null)
const homeSearching = ref(false)
const homeSearchError = ref('')
let homeSearchTimer = 0
let homeSearchSeq = 0

function policyKind(p: Policy): 'local' | 'cloud' | 'other' {
  if (p.type === 'local') return 'local'
  if (/cloud|baidu|aliyun|onedrive|s3|cos|oss|webdav/i.test(p.type + ' ' + p.name)) return 'cloud'
  return 'other'
}
function policyName(id: number): string {
  const p = policies.value.find(x => x.id === id)
  return p ? p.name : `存储 #${id}`
}
function storagePct(p: Policy): number {
  if (!p.totalBytes || p.totalBytes <= 0) return 0
  return Math.max(0, Math.min(100, (p.usageBytes / p.totalBytes) * 100))
}
function storageMeta(p: Policy): string {
  if (p.totalBytes && p.totalBytes > 0) return `${formatBytes(p.usageBytes)} 已用 / ${formatBytes(p.totalBytes)}`
  return `${formatBytes(p.usageBytes)} 已用 · 不限量`
}
async function loadHome(showLoading = true, refreshUsage = false) {
  if (showLoading) loadingHome.value = true
  homeError.value = ''
  const [pr, rr, sr] = await Promise.allSettled([fsApi.policies(refreshUsage), fsApi.recentList(), fsApi.starList()])
  if (pr.status === 'fulfilled') policies.value = pr.value || []
  else homeError.value = (pr.reason as any)?.message || '读取存储列表失败'
  if (rr.status === 'fulfilled') recent.value = rr.value || []
  if (sr.status === 'fulfilled') stars.value = sr.value || []
  loadingHome.value = false
}
function refreshHome() {
  if (homeQuery.value.trim()) runHomeSearch()
  void loadHome(false, true)
}
function runHomeSearch() {
  const q = homeQuery.value.trim()
  const seq = ++homeSearchSeq
  if (!q) { homeHits.value = null; homeSearchError.value = ''; homeSearching.value = false; return }
  homeSearching.value = true; homeSearchError.value = ''
  fsApi.globalSearch(q).then(r => { if (seq === homeSearchSeq) homeHits.value = r || [] })
    .catch((e: any) => { if (seq === homeSearchSeq) { homeHits.value = []; homeSearchError.value = e?.message || '搜索失败' } })
    .finally(() => { if (seq === homeSearchSeq) homeSearching.value = false })
}
watch(homeQuery, q => {
  window.clearTimeout(homeSearchTimer)
  if (!q.trim()) { homeHits.value = null; homeSearchError.value = ''; homeSearching.value = false; return }
  homeSearchTimer = window.setTimeout(runHomeSearch, 300)
})

function recentTileStyle(r: { name: string; isDir: boolean }) {
  if (r.isDir) return { background: 'linear-gradient(145deg,#ffd76e,#f0a22e)', color: '#7a4b00' }
  const m = kindMeta(kindOf({ name: r.name, isDir: false, ext: '' } as any))
  return { background: m.bg, color: m.fg }
}
function openPolicy(p: Policy) { void navigateTo(p.id, '/') }
async function openRecent(r: RecentItem) {
  const pid = r.policyId
  if (r.isDir) { await navigateTo(pid, r.path); return }
  await navigateTo(pid, parentPath(r.path))
  const found = items.value.find(x => x.path === r.path)
  if (found && !found.isDir) openPreview(found, pid)
}
async function openStar(st: StarItem) {
  const pid = st.policyId
  if (st.isDir) { await navigateTo(pid, st.path); return }
  await navigateTo(pid, parentPath(st.path))
  const found = items.value.find(x => x.path === st.path)
  if (found && !found.isDir) openPreview(found, pid)
}
function openHit(hit: SearchHit) {
  if (hit.isDir) { void navigateTo(hit.policyId, hit.path); return }
  fsApi.recentRecord(hit.policyId, hit.path, hit.name, false).catch(() => {})
  previewState.value = { policyId: hit.policyId, item: hit, siblings: [hit] }
}
function openTransfers() { windows.open('tasks', {}, { title: '传输' }) }
function openShortcut(id: string) { windows.open(id, {}, { title: id === 'recycle' ? '回收站' : id === 'settings' ? '设置' : '传输' }) }

// ---------- 目录 ----------
const items = ref<FileItem[]>([])
const dirLoading = ref(false)
const dirError = ref('')
let dirSeq = 0
const sortedItems = computed(() => [...items.value].sort((a, b) => {
  if (a.isDir !== b.isDir) return a.isDir ? -1 : 1
  return a.name.localeCompare(b.name, 'zh-Hans-CN', { numeric: true, sensitivity: 'base' })
}))
const currentPolicy = computed(() => policies.value.find(p => p.id === policyId.value))
const canUpload = computed(() => currentPolicy.value?.uploadCapable !== false)
const crumbs = computed(() => {
  const out = [{ name: policyName(policyId.value || 0), path: '/' }]
  if (path.value === '/') return out
  const segs = path.value.split('/').filter(Boolean)
  let acc = ''
  for (const s of segs) { acc += '/' + s; out.push({ name: s, path: acc }) }
  return out
})
const thumbErr = reactive(new Set<string>())
function thumbable(it: FileItem): boolean {
  const k = kindOf(it)
  return !it.isDir && (k === 'image' || k === 'video')
}
function showThumb(it: FileItem): boolean { return !!policyId.value && thumbable(it) }
function tileStyle(it: FileItem): Record<string, string> {
  if (it.isDir) return { background: 'linear-gradient(145deg,#ffd76e,#f0a22e)', color: '#7a4b00' }
  const m = kindMeta(kindOf(it))
  return { background: m.bg, color: m.fg }
}
function rowMeta(it: FileItem): string {
  if (it.isDir) return '文件夹'
  const m = kindMeta(kindOf(it))
  const parts = [m.label, formatBytes(it.size)]
  if (it.modTime) parts.push(formatTime(it.modTime))
  return parts.join(' · ')
}
function resetDirTransient() {
  selected.value = []
  query.value = ''
  searchResults.value = null
  searchError.value = ''
  sheetItem.value = null
  thumbErr.clear()
  if (scrollEl.value) scrollEl.value.scrollTop = 0
}
async function loadDir(showLoading = true) {
  if (policyId.value === null) return
  const seq = ++dirSeq
  if (showLoading) dirLoading.value = true
  dirError.value = ''
  try {
    const res = await fsApi.list(policyId.value, path.value)
    if (seq !== dirSeq) return
    items.value = res.items || []
  } catch (e: any) {
    if (seq !== dirSeq) return
    items.value = []
    dirError.value = e?.message || '读取目录失败'
  } finally {
    if (seq === dirSeq) dirLoading.value = false
  }
}
async function navigateTo(pid: number, p: string) {
  policyId.value = pid
  path.value = p || '/'
  items.value = []
  resetDirTransient()
  await nextTick()
  if (scrollEl.value) scrollEl.value.scrollTop = 0
  await loadDir()
}
function goUp() {
  if (policyId.value === null) return
  if (path.value === '/') { policyId.value = null; path.value = '/'; items.value = []; resetDirTransient(); void loadHome(false); return }
  void navigateTo(policyId.value, parentPath(path.value))
}
function topBack() {
  if (selectionMode.value) { selected.value = []; return }
  if (view.value === 'home') { emit('back'); return }
  if (path.value === '/') { policyId.value = null; path.value = '/'; items.value = []; resetDirTransient(); void loadHome(false); return }
  goUp()
}

// 目录内搜索
const query = ref('')
const searchResults = ref<FileItem[] | null>(null)
const searchLoading = ref(false)
const searchError = ref('')
let searchTimer = 0
let searchSeq = 0
function runSearch() {
  const q = query.value.trim()
  const seq = ++searchSeq
  if (!q || policyId.value === null) { searchResults.value = null; searchError.value = ''; searchLoading.value = false; return }
  searchLoading.value = true; searchError.value = ''
  fsApi.search(policyId.value, q, path.value).then(r => { if (seq === searchSeq) searchResults.value = r || [] })
    .catch((e: any) => { if (seq === searchSeq) { searchResults.value = []; searchError.value = e?.message || '搜索失败' } })
    .finally(() => { if (seq === searchSeq) searchLoading.value = false })
}
watch(query, q => {
  window.clearTimeout(searchTimer)
  if (!q.trim()) { searchResults.value = null; searchError.value = ''; searchLoading.value = false; return }
  searchTimer = window.setTimeout(runSearch, 280)
})

// ---------- 长按与选择 ----------
const selected = ref<string[]>([])
const selectionMode = computed(() => selected.value.length > 0)
const selectableItems = computed<FileItem[]>(() => query.value.trim() ? (searchResults.value || []) : sortedItems.value)
const allSelected = computed(() => selectableItems.value.length > 0 && selectableItems.value.every(x => selected.value.includes(x.path)))
let lastLongPressAt = 0
let pressTimer = 0
let pressX = 0; let pressY = 0
function clearPress() { if (pressTimer) { window.clearTimeout(pressTimer); pressTimer = 0 } }
function rowDown(e: PointerEvent, it: FileItem) {
  if (e.pointerType === 'mouse' && e.button !== 0) return
  pressX = e.clientX; pressY = e.clientY
  clearPress()
  pressTimer = window.setTimeout(() => {
    lastLongPressAt = Date.now()
    sheetItem.value = null
    if (!selected.value.includes(it.path)) selected.value = [...selected.value, it.path]
    if (navigator.vibrate) { try { navigator.vibrate(12) } catch { /* ignore */ } }
  }, 470)
}
function rowMove(e: PointerEvent) {
  if (pressTimer && Math.hypot(e.clientX - pressX, e.clientY - pressY) > 10) clearPress()
}
function rowUp() { clearPress() }
function toggleSelect(it: FileItem) {
  const i = selected.value.indexOf(it.path)
  if (i >= 0) selected.value = selected.value.filter(p => p !== it.path)
  else selected.value = [...selected.value, it.path]
}
function toggleSelectAll() {
  if (allSelected.value) selected.value = []
  else selected.value = selectableItems.value.map(x => x.path)
}
function selectedItems(): FileItem[] { return selectableItems.value.filter(x => selected.value.includes(x.path)) }
function rowTap(it: FileItem) {
  if (Date.now() - lastLongPressAt < 600) return
  if (selectionMode.value) { toggleSelect(it); return }
  openItem(it)
}
function openItem(it: FileItem) {
  if (it.isDir) { void navigateTo(policyId.value!, it.path); return }
  if (policyId.value !== null) fsApi.recentRecord(policyId.value, it.path, it.name, false).catch(() => {})
  openPreview(it, policyId.value!)
}
function openPreview(it: FileItem, pid: number) {
  const siblings = pid === policyId.value && !query.value.trim() ? sortedItems.value : [it]
  previewState.value = { policyId: pid, item: it, siblings }
}

// ---------- 操作菜单 ----------
const sheetItem = ref<FileItem | null>(null)
function openSheet(it: FileItem) {
  if (selectionMode.value) { toggleSelect(it); return }
  closePressTimer()
  sheetItem.value = it
}
function closePressTimer() { clearPress() }
function sheetOpen() { const it = sheetItem.value; sheetItem.value = null; if (it) openItem(it) }
function sheetShare() { const it = sheetItem.value; sheetItem.value = null; if (it) openShare(it, policyId.value!) }
function sheetDownload() { const it = sheetItem.value; sheetItem.value = null; if (it) downloadItems([it], policyId.value!, it.isDir ? `${it.name}.zip` : it.name) }
function sheetRename() { const it = sheetItem.value; sheetItem.value = null; if (it) renameState.value = { item: it, name: it.name, busy: false, error: '' } }
function sheetDest(mode: 'move' | 'copy') { const it = sheetItem.value; sheetItem.value = null; if (it) openDest(mode, [it], policyId.value!) }
function sheetSelect() { const it = sheetItem.value; sheetItem.value = null; if (it) { lastLongPressAt = 0; selected.value = [it.path] } }
function sheetProps() { const it = sheetItem.value; sheetItem.value = null; if (it) openProps(it, policyId.value!) }
function sheetDelete() { const it = sheetItem.value; sheetItem.value = null; if (it) deleteState.value = { policyId: policyId.value!, items: [it], busy: false, error: '' } }

function selectedAction(mode: 'move' | 'copy') {
  const list = selectedItems()
  if (list.length) openDest(mode, list, policyId.value!)
}
function shareSelected() {
  const list = selectedItems()
  if (list.length === 1) openShare(list[0], policyId.value!)
}
function askDeleteSelected() {
  const list = selectedItems()
  if (list.length) deleteState.value = { policyId: policyId.value!, items: list, busy: false, error: '' }
}
function downloadSelected() {
  const list = selectedItems()
  if (!list.length) return
  if (list.length === 1 && !list[0].isDir) downloadItems(list, policyId.value!, list[0].name)
  else downloadItems(list, policyId.value!, `${pathName(path.value) === '/' ? policyName(policyId.value || 0) : pathName(path.value)}_打包.zip`)
}

// ---------- 下载 ----------
function downloadItems(list: FileItem[], pid: number, filename: string) {
  if (!list.length) return
  const a = document.createElement('a')
  a.href = downloadUrl(pid, list.map(x => x.path))
  a.download = filename || 'download'
  a.rel = 'noopener'
  document.body.appendChild(a); a.click(); a.remove()
  toast(list.length > 1 || list[0].isDir ? '已交给浏览器打包下载' : '已交给浏览器下载')
}

// ---------- 新建文件夹 ----------
const newFolderOpen = ref(false)
const newFolderName = ref('')
const newFolderBusy = ref(false)
const newFolderError = ref('')
watch(newFolderOpen, v => { if (v) nextTick(() => newFolderInput.value?.focus()) })
async function execMkdir() {
  const name = newFolderName.value.trim()
  if (!name || newFolderBusy.value || policyId.value === null) return
  if (/[\\/]/.test(name)) { newFolderError.value = '名称不能包含 / 或 \\'; return }
  newFolderBusy.value = true; newFolderError.value = ''
  try {
    await fsApi.mkdir(policyId.value, path.value, name)
    newFolderOpen.value = false; newFolderName.value = ''
    toast('文件夹已创建'); await loadDir(false)
  } catch (e: any) { newFolderError.value = e?.message || '创建失败' }
  finally { newFolderBusy.value = false }
}

// ---------- 重命名 ----------
const renameState = ref<{ item: FileItem; name: string; busy: boolean; error: string } | null>(null)
async function execRename() {
  const st = renameState.value
  if (!st || st.busy || policyId.value === null) return
  const name = st.name.trim()
  if (!name || name === st.item.name) { renameState.value = null; return }
  if (/[\\/]/.test(name)) { st.error = '名称不能包含 / 或 \\'; return }
  st.busy = true; st.error = ''
  try {
    await fsApi.rename(policyId.value, st.item.path, name)
    renameState.value = null; toast('已重命名'); await loadDir(false)
  } catch (e: any) { st.error = e?.message || '重命名失败'; st.busy = false }
}

// ---------- 删除 ----------
const deleteState = ref<{ policyId: number; items: FileItem[]; busy: boolean; error: string } | null>(null)
const deleteTitle = computed(() => {
  const s = deleteState.value
  if (!s) return ''
  if (s.items.length === 1) return `「${s.items[0].name}」${s.items[0].isDir ? '（含其中所有内容）' : ''}`
  return `已选择 ${s.items.length} 项，删除后可在回收站恢复。`
})
async function execDelete() {
  const s = deleteState.value
  if (!s || s.busy) return
  s.busy = true; s.error = ''
  try {
    await fsApi.remove(s.policyId, s.items.map(x => x.path))
    deleteState.value = null
    if (s.policyId === policyId.value) { selected.value = []; await loadDir(false) }
    toast('已移入回收站')
  } catch (e: any) { s.error = e?.message || '删除失败'; s.busy = false }
}

// ---------- 属性 ----------
const propsState = ref<{ policyId: number; item: FileItem; data: FileProps | null; loading: boolean; error: string } | null>(null)
async function openProps(it: FileItem, pid: number) {
  propsState.value = { policyId: pid, item: it, data: null, loading: true, error: '' }
  try {
    const data = await fsApi.properties(pid, it.path)
    if (propsState.value?.item.path === it.path) { propsState.value.data = data; propsState.value.loading = false }
  } catch (e: any) {
    if (propsState.value?.item.path === it.path) { propsState.value.error = e?.message || '读取属性失败'; propsState.value.loading = false }
  }
}

// ---------- 分享 ----------
const expireOptions = [{ days: 0, label: '永久有效' }, { days: 1, label: '1 天' }, { days: 7, label: '7 天' }, { days: 30, label: '30 天' }]
const shareState = ref<{ policyId: number; item: FileItem; password: string; expireDays: number; allowDownload: boolean; previewEnabled: boolean; busy: boolean; result: ShareCreated | null; error: string } | null>(null)
const shareLink = computed(() => shareState.value?.result ? `${location.origin}${location.pathname}#/s/${shareState.value.result.token}` : '')
function openShare(it: FileItem, pid: number) {
  shareState.value = { policyId: pid, item: it, password: '', expireDays: 7, allowDownload: true, previewEnabled: true, busy: false, result: null, error: '' }
}
async function createShare() {
  const s = shareState.value
  if (!s || s.busy) return
  s.busy = true; s.error = ''
  try {
    const r = await shareApi.create({
      policyId: s.policyId, path: s.item.path,
      password: s.password.trim() || undefined,
      expireDays: s.expireDays || undefined,
      allowDownload: s.allowDownload, previewEnabled: s.previewEnabled
    })
    s.result = r
  } catch (e: any) { s.error = e?.message || '创建分享失败' }
  finally { s.busy = false }
}
async function copyText(text: string) {
  try { await navigator.clipboard.writeText(text); toast('已复制到剪贴板'); return } catch { /* fallback */ }
  try {
    const ta = document.createElement('textarea')
    ta.value = text; ta.style.position = 'fixed'; ta.style.opacity = '0'; document.body.appendChild(ta); ta.select()
    document.execCommand('copy'); ta.remove(); toast('已复制到剪贴板')
  } catch { toast('复制失败，请长按链接手动复制') }
}

// ---------- 移动 / 复制 ----------
const destState = ref<{ mode: 'move' | 'copy'; sourcePolicyId: number; items: FileItem[]; destPolicyId: number; destPath: string; dirs: FileItem[]; loading: boolean; error: string; busy: boolean } | null>(null)
function openDest(mode: 'move' | 'copy', list: FileItem[], sourcePid: number) {
  destState.value = { mode, sourcePolicyId: sourcePid, items: list, destPolicyId: sourcePid, destPath: '/', dirs: [], loading: true, error: '', busy: false }
  void loadDest()
}
async function loadDest() {
  const s = destState.value
  if (!s) return
  s.loading = true; s.error = ''
  const seq = destSeq = destSeq + 1
  try {
    const res = await fsApi.list(s.destPolicyId, s.destPath)
    if (destState.value !== s || seq !== destSeq) return
    s.dirs = (res.items || []).filter(x => x.isDir).sort((a, b) => a.name.localeCompare(b.name, 'zh-Hans-CN', { numeric: true }))
  } catch (e: any) { if (destState.value === s && seq === destSeq) { s.dirs = []; s.error = e?.message || '读取目标目录失败' } }
  finally { if (destState.value === s && seq === destSeq) s.loading = false }
}
let destSeq = 0
function destEnter(d: FileItem) { const s = destState.value; if (!s) return; s.destPath = joinPath(s.destPath, d.name); s.error = ''; void loadDest() }
function destBack() {
  const s = destState.value
  if (!s) return
  if (s.busy) return
  if (s.destPath === '/') { destState.value = null; return }
  s.destPath = parentPath(s.destPath); s.error = ''; void loadDest()
}
function destSwitchPolicy(e: Event) {
  const s = destState.value
  if (!s) return
  s.destPolicyId = Number((e.target as HTMLSelectElement).value)
  s.destPath = '/'; s.error = ''
  void loadDest()
}
async function execDest() {
  const s = destState.value
  if (!s || s.busy) return
  s.busy = true; s.error = ''
  try {
    const payload = s.items.map(x => ({ policyId: s.sourcePolicyId, path: x.path }))
    if (s.destPolicyId === s.sourcePolicyId && s.mode === 'move') {
      await fsApi.move(s.sourcePolicyId, payload.map(x => x.path), s.destPath)
      destState.value = null
      toast('已移动到目标位置')
      if (policyId.value !== null) { selected.value = []; await loadDir(false) }
    } else {
      // 复制/跨盘剪切走后台任务：有进度对话框、可取消，完成后自动刷新
      await fileOps.start(s.mode === 'move' ? 'move' : 'copy', s.destPolicyId, s.destPath, payload, false)
      destState.value = null
      if (policyId.value !== null) selected.value = []
      toast(s.mode === 'move' ? '已开始剪切任务' : '已开始复制任务')
    }
  } catch (e: any) { s.error = e?.message || (s.mode === 'move' ? '移动失败' : '复制失败'); s.busy = false }
}

// ---------- 预览 ----------
const previewState = ref<{ policyId: number; item: FileItem; siblings: FileItem[] } | null>(null)
function onPreviewShare(it: FileItem) {
  const pid = previewState.value?.policyId ?? policyId.value
  previewState.value = null
  if (pid !== null) openShare(it, pid)
}
function onPreviewDelete(it: FileItem) {
  const pid = previewState.value?.policyId ?? policyId.value
  previewState.value = null
  if (pid !== null) deleteState.value = { policyId: pid, items: [it], busy: false, error: '' }
}

// ---------- 上传 ----------
const fileInput = ref<HTMLInputElement | null>(null)
const mediaInput = ref<HTMLInputElement | null>(null)
const cameraInput = ref<HTMLInputElement | null>(null)
const dirInput = ref<HTMLInputElement | null>(null)
const uploadSheetOpen = ref(false)
function openUploadSheet() {
  if (!canUpload.value) { toast('当前存储不支持上传'); return }
  uploadSheetOpen.value = true
}
function pickUpload(kind: 'files' | 'media' | 'camera' | 'folder') {
  uploadSheetOpen.value = false
  if (!canUpload.value || policyId.value === null) { toast('当前存储不支持上传'); return }
  const el = kind === 'files' ? fileInput.value : kind === 'media' ? mediaInput.value : kind === 'camera' ? cameraInput.value : dirInput.value
  el?.click()
}
function startUpload(kind: 'files' | 'media' | 'camera' | 'folder') { pickUpload(kind) }
async function onPicked(e: Event) {
  const input = e.target as HTMLInputElement
  const files = Array.from(input.files || [])
  input.value = ''
  if (!files.length || policyId.value === null) return
  try {
    await transfer.addFiles(policyId.value, path.value, files)
    toast(`已加入上传队列（${files.length} 项）`)
  } catch (err: any) { toast(err?.message || '加入上传队列失败') }
}
const uploadTask = computed<TransferTask | undefined>(() => {
  for (let i = transfer.tasks.length - 1; i >= 0; i--) {
    const t = transfer.tasks[i]
    if (t.policyId === policyId.value && ['uploading', 'hashing', 'merging', 'queued', 'paused'].includes(t.status)) return t
  }
  return undefined
})
function uploadTaskLabel(t: TransferTask): string {
  const map: Record<string, string> = { queued: '排队中', hashing: '校验中', uploading: '上传中', merging: '合并中', paused: '已暂停' }
  const speed = t.speed > 0 ? ` · ${formatBytes(t.speed)}/s` : ''
  return (map[t.status] || t.status) + speed
}
const doneCount = computed(() => transfer.tasks.filter(t => t.policyId === policyId.value && t.parent === path.value && ['done', 'instant', 'skipped'].includes(t.status)).length)
watch(doneCount, (n, o) => { if (n > o && policyId.value !== null) void loadDir(false) })

// ---------- 返回键 ----------
function closeOverlays(): boolean {
  if (uploadSheetOpen.value) { uploadSheetOpen.value = false; return true }
  if (sheetItem.value) { sheetItem.value = null; return true }
  if (newFolderOpen.value) { newFolderOpen.value = false; return true }
  if (renameState.value) { renameState.value = null; return true }
  if (deleteState.value) { deleteState.value = null; return true }
  if (propsState.value) { propsState.value = null; return true }
  if (shareState.value) { shareState.value = null; return true }
  if (destState.value) { destBack(); return true }
  if (previewState.value) { previewState.value = null; return true }
  return false
}
/** 供 MobileAppFrame 调用：返回 true 表示已在应用内部处理，不再关闭窗口 */
function handleBack(): boolean {
  clearPress()
  if (closeOverlays()) return true
  if (selectionMode.value) { selected.value = []; return true }
  if (view.value === 'dir') {
    if (query.value.trim()) { query.value = ''; return true }
    goUp(); return true
  }
  return false
}
defineExpose({ handleBack })

onMounted(async () => {
  await loadHome(false)
  if (policyId.value !== null) await loadDir()
})

onBeforeUnmount(() => {
  clearPress()
  window.clearTimeout(toastTimer)
  window.clearTimeout(homeSearchTimer)
  window.clearTimeout(searchTimer)
})
</script>