# 前端重读报告 13：apps 媒体/工具应用 + utils（2026-12-14）

> 依据：本地镜像 `C:\Users\john-\.dsh\remote-workspaces\wmxjw2r6diw5r` 下磁盘文件；未访问网络。行数以实际文件为准。
> 状态：进行中（本文件随读随写；未读文件在末尾列出）。

## 1. apps/PdfReader.vue（63 行）
- 职责：PDF 阅读器壳。非 pdfjs 移植版，而是同源 iframe 加载 vendored 官方 pdf.js viewer（`/vendor/pdfjs/web/viewer.html?file=<encodeURIComponent(rawUrl(policyId,path))>`），零胶水代码，自带目录/搜索/缩放/旋转/打印/全屏。
- 接口：props `{winId, props}`，`props.props = {policyId, path}`；无 emits。
- 依赖：`rawUrl`（api/modules）、AppIcon。被 themes/registry APP_COMPONENTS 懒加载（键 pdfreader，待核）。
- 关键逻辑：`viewerSrc` computed（L46-47）；`bust` ref 计数做缓存击穿（`&_r=`）；iframe `@load` 只标记"已就绪"（注释明言 pdf.js 渲染异步，不精确探测 canvas）；`openTab` window.open 新标签。
- 异常点：无明显 bug。`hasFile = !!policyId && !!path`，policyId=0 视为无文件。**注册状态：未注册（死代码）**——registry pdfreader 现走 webappLoader('pdfjs')，全库无 import（见 §26）。

## 2. apps/PdfBox.vue（120 行）
- 职责：PDF 工具箱（服务端 pdfcpu）：单文件=页数信息+按页拆分（每份 1/2/3/5/10/20 页）；多文件=按顺序合并（上下移调整顺序，输出名可留空）。与 PdfReader 职责不同：这是"处理"，不是"阅读"。
- 接口：props `{winId, props}`，`props.props = {policyId, paths: string[]}`；无 emits。
- 依赖：`fsApi.pdfInfo/pdfSplit/pdfMerge`、useToast、useWindows（openDir 打开 explorer 窗口展示产物目录）。
- 关键逻辑：`single = paths.length===1` 分流；`doSplit` 调 `fsApi.pdfSplit(policyId, paths[0], span)` 返回 `{count, dir}`；`doMerge` 调 `fsApi.pdfMerge(policyId, paths, outName||undefined)` 返回 `{name, path}`；产物保存回原目录不改源文件（头部文案）。
- 异常点：L86 `doInfo` 只是 `loadInfo` 的包装且仅 onMounted 调用一次——冗余但非死代码（被 onMounted(doInfo) 引用）。`move()` 就地 swap ref 数组元素，响应式正常。无 TODO。

## 3. apps/MediaViewer.vue（400 行）
- 职责：统一媒体播放器。视频=Artplayer，音乐=APlayer（`// @ts-ignore` import 'aplayer'，官方无类型）。多文件列表可上下曲导航。
- 接口：props `{winId, props}`，`props.props = {policyId?, path?, name?, ext?, list?, startAt?}`；无 emits；向外派发 window 事件 `cp-media-poster`（key=policyId:path, dataURL）。
- 依赖：artplayer、aplayer+css、getToken（http）、fsApi/rawUrl/settingsApi/coverUrl（modules）、fetchWave/fetchSprite/WaveMeta（utils/mediaPrep）、useSession、AppIcon。被 MediaCenter、资源管理器（openFileByType 'mediaviewer'/'picasa' 旁路）打开。
- 关键逻辑与数据流：
  - 列表兜底（L56-58）：list 不含当前 path 时退化为单曲，防止播错文件。
  - 转码播放：`transcodeAvailable = site.transcodeMode==='auto'||'sw'`（L63-66，注释说 off/auto/sw 但代码排除 off——若后端有 'off' 值则注释与代码不完全一致，需对照后端）；勾选后 URL 换 `/api/fs/transcode?policyId=&path=&t=<token>`（L69，token 走 query 符合 ?t= 约定）；`transcodeHard = mode==='auto'`（UI 文案"优先硬件"）。
  - 封面：`coverUrl(policyId,path)` 即服务端 `?cover=1` 提取内嵌封面（mp3 ID3v2/flac PICTURE/ogg），先 fetch 验证（6s AbortController、>4MB 丢弃）再 createObjectURL；换曲延迟 2s revoke 旧 URL（L91）。
  - B7 波形边车：`fetchWave` 取 peaks（上传时回填），canvas 按 DPR 绘制，已播部分 #4cc2ff，点击定位 `ap.seekTo(frac*duration)`。
  - 观看进度：用户设置 KV `media_progress`（Record<"policyId:path", {pos,dur,at}>）；保存门槛 pos>5s 且 pos<dur-5；timeupdate 每 10s 节流保存、pause 即存、ended 清除并自动下一曲；续播点=startAt（媒体中心"继续观看"显式传入）> 已保存进度（且 pos<dur*0.9）。
  - 海报：KV `media_posters`，播放 ready 后 seek 到 min(1, dur*0.1) 抓帧，canvas 缩到 ≤320px JPEG q0.6，>120KB 丢弃；LRU 上限 POSTER_MAX=48（按插入序淘汰）；写入后派发 `cp-media-poster` 通知媒体中心。
  - 字幕/歌词：同目录同名前缀 `.srt/.vtt`（Artplayer subtitle，rawUrl 直链）与 `.lrc`（APlayer lrcType:2 字符串）。
  - 拖动预览：`fetchSprite` 取 sprite 边车（pngUrl+meta{n,cols,w,h}）设 `art.thumbnails`；无则 404 静默降级。
  - 竞态控制：`building` 自增令牌，异步回调均校验 token 后再落地。
- 异常点：
  - L62 注释"站点开启视频转码（off/auto/sw）"与 L65 代码只认 auto/sw：若后端存在 'off' 档，注释误导；若 'off' 即关闭，则注释枚举冗余。属注释与代码轻微矛盾，待对照后端 site 字段。
  - `transcodeUrl` 用 `getToken()` 拼 `&t=`：符合约定。
  - APlayer 无类型（@ts-ignore）已注明。
  - `watch([idx, isVideo], build)`：isVideo 变化也触发重建，正常。

## 4. apps/MediaCenter.vue（395 行）
- 职责：媒体中心四页签：继续观看 / 视频 / 音乐 / 播放列表。前端扫描媒体库 + 用户 KV 元数据。
- 接口：无 props 数据（只 winId/props 壳）；打开 mediaviewer 窗口（store.open）；监听 `cp-media-poster` 事件即时刷海报。
- 依赖：fsApi.policies/list、settingsApi.get/set、coverUrl、useWindows、useUiDialog/useToast。
- 关键逻辑：
  - 扫描 `rescan()`（L181-212）：对所有 policy BFS，上限 dirsVisited<400、found<3000、深度<5；VIDEO_EXTS=[mp4,webm,mkv,mov,m4v]，AUDIO_EXTS=[mp3,wav,ogg,flac,m4a,aac]（注意与 mobileBackup 的 VID/IMG 清单不一致，属两处独立清单）。
  - 元数据全存用户设置 KV：`media_progress`、`media_playlists`、`media_posters`（loadMeta L219-228 一次取三键）。
  - 继续观看 `recent` computed：门槛 pos>5 && dur>0 && pos<dur*0.95（与播放器保存门槛一致），按 at 倒序取 24；`playRecent` 按条目自身 kind 取列表（L243-246 注释解释：不能用 items.value，recent 页签下它解析成音乐列表会播错）。
  - L127-129 重要注释：`progress` 必须用 ref——普通 let 首次求值不建立响应式依赖，"继续观看"永远为空。改动痕迹/修复注释。
  - 播放列表：Playlist{id,name,kind,items}，id='pl'+Date36+rand4；增删改都 `settingsApi.set('media_playlists', JSON)`；无后端表。
  - 音乐封面：`hasCover` = COVER_EXTS(mp3,flac,ogg,oga,opus) 且不在 noCover 集；img @error 记入 noCover（会话内不再重试）。
- 异常点：`openPlayer` 传 startAt 仅 playRecent 用；`playPl` 不传 startAt（列表整体播放从头）。`rescan` 串行 await 每个目录，大库慢但有上限保护。无明显 bug。

## 5. apps/ImageViewer.vue（231 行）
- 职责：图片查看器（Picasa 式灯箱）：缩放/旋转/翻转/拖拽/EXIF 面板/全屏/下载/胶片条翻页。
- 接口：props `{winId, props}`，`props.props={policyId,path,list?}`；无 emits；键盘 ←→ + - r f i。
- 依赖：rawUrl/downloadUrl、AppIcon、动态 `import('exifr')`（懒加载）。
- 关键逻辑：EXIF 面板 `loadExif()`（L84-131）：fetch rawUrl 全量 arrayBuffer → exifr.parse 一次读全部段（含 GPS）；`exifSeq` 序号防串图；展示拍摄时间/相机/镜头/焦距/光圈/快门/ISO/白平衡/测光/曝光程序/尺寸/作者/软件/版权/GPS；GPS 生成 openstreetmap 链接。切图重置 zoom/rot/flip/offset，EXIF 打开时重载。缩放 0.1–8，滚轮 ±0.15，双击 fitToggle（1↔2/1.4–4 倍），zoom>1 才可拖拽。下载 `window.open(downloadUrl(policyId,[path]))`。
- 异常点：EXIF 拉的是原图全量字节（大图流量大，无裁剪）——设计取舍非 bug。**注册状态：未注册（死代码，registry L72 注释：imageviewer 已下线，保留作回退参照）**。`idx` 初始 `Math.max(0, findIndex)`：列表不含当前 path 时落 0（与 MediaViewer 的"退化为单曲"策略不同，可能播错张，但调用方一般传单条目）。filmstrip key=it.path 假定 list 内 path 唯一。

## 6. apps/ImageEditor.vue（157 行）
- 职责：canvas 图片编辑器：旋转 ±90/水平垂直翻转/亮度对比度饱和度（0–200，ctx.filter）；保存=toBlob 后分块上传覆盖原文件（与 OfficeEditor 同款 /upload/init→chunk→complete）。
- 接口：props `{winId, props}`，`{policyId, path, ext?}`；无 emits；成功后派发 `cp-refresh-explorer`。
- 依赖：fsApi.rawUrl、post/put（http）、useToast。
- 关键逻辑：加载 fetch rawUrl → createImageBitmap → toImage 转 HTMLImageElement；`render()` 按 rot 交换画布宽高、ctx.filter 色彩、translate/rotate/scale 后 drawImage。保存 mime 按 ext（png/webp/gif/jpeg），L118-120 有修复注释："原先把质量写在第 2 位（toBlob 第 2 参是 MIME），非 PNG/GIF 时导出实际仍是 PNG"——现第 3 参传 0.92。chunkSize=8MB，hash:''（不秒传）。
- 异常点（疑似 bug）：
  - 翻转按钮 `@click="flipH = !flipH"` / flipV 均**没有调用 render()**——只改状态不重绘，画面不更新直到下一次其他操作触发 render（亮度滑条 @input 有调）。对照 rotate() 有 render()。疑似遗漏 bug。
  - L68 `bmp instanceof HTMLImageElement`：createImageBitmap 永不返回 HTMLImageElement，该分支恒假（防御性死代码，无害）。
  - L28 import 的 `watch` 未见使用（死 import）。
  - 覆盖保存不带版本接口（不走 SaveVersion），旧图被直接覆盖；注释明言"覆盖原文件"。**注册状态：未注册（死代码）**——registry imageeditor 现走 webappLoader('tui_image')，全库无 import。

## 7. apps/Photos.vue（202 行）
- 职责：图库（相册）：选定目录递归收集图片（客户端遍历 /fs/list，MAX_PHOTOS=300、MAX_DIRS=80 子目录限），按月份分组（EXIF 拍摄时间优先，回落 modTime），缩略图 `/fs/raw?thumb=1`（服务端缓存），点击开灯箱。
- 接口：props `{winId, props}`；无数据 props；打开 'picasa' 应用（openFileByType，transfer store）。
- 依赖：fsApi.policies、get（http 直调 `/fs/list`、`/fs/photo-times`）、openFileByType（stores/transfer）、useToast。
- 关键逻辑：`walk()` 递归收集（IMG_EXTS=jpg,jpeg,png,gif,webp,bmp；不含 heic——与 mobileBackup 的 IMG 清单不同）；C3 时间流：`/fs/photo-times?policyId=&path=` 一次取回 Record<path, "2024:05:12 10:30:00">，`exifToMs` 正则解析，失败降级 mtime；分组按月 YYYY-MM 新→旧；有 EXIF 的格子打"EXIF"角标。
- 异常点：
  - L26 空态文案三元两臂相同：`dir==='/' ? '该目录（含子目录）没有图片' : '该目录（含子目录）没有图片'`——死分支/未完成文案。
  - `thumbUrl = rawUrl(...) + '&thumb=1'`：依赖 rawUrl 已带 `?t=` 查询参数（若 rawUrl 无 query 则 '&' 拼错——需对照 api/modules rawUrl 实现）。
  - 未引用 mobileBackup（相册备份链路不在此文件；见 utils 节）。
  - openViewer 传 `list: photos.value`（全量 300 张）给 picasa 灯箱。

## 8. utils/mobileBackup.ts（154 行）
- 职责：B9 相册自动备份（纯前端）。File System Access 浏览器：目录句柄存 IndexedDB（db 'cp_backup' v1，store 'cfg' + 'seen'{keyPath:'k'}），应用打开期间定时扫描增量上传；不支持的浏览器退化手动选照片。开关存用户设置 KV `mobile_backup`（on/off）。上传目标目录 `BACKUP_DIR='/手机备份'`，走 transfer 泵（addFiles 回调注入）。
- 导出：`BACKUP_DIR`、`fsApiSupported()`、`pickBackupDir(): 'ok'|'unsupported'|'cancelled'`（showDirectoryPicker mode:'read'，需用户手势）、`getBackupHandle()`、`clearBackupDir()`、`runBackup(policyId, addFiles, manualFiles?): Promise<number>`、`startBackupLoop(shouldRun, once): number`（10 分钟 interval + 进入桌面 20s 后先扫一轮）。
- 关键逻辑：游标 key=`name|size|lastModified`；IMG 含 heic/heif，VID=[mp4,webm,mov,mkv,avi,m4v]；WALK_MAX=3000、WALK_DEPTH=4；自动模式先 queryPermission 再 requestPermission，未授权静默返回 0；**先 markSeen 再上传**（L140 注释：半途刷新不重复上传一摞，漏的靠下次手动补——有意的取舍，代价是上传失败的文件不会自动重试）。
- 异常点：谁调用 runBackup/startBackupLoop 待查（Photos.vue 未引用；应在桌面 shell 或设置应用）。pickBackupDir 成功即写 KV 'on'，clearBackupDir 写 'off'。

## 9. apps/ArchiveViewer.vue（509 行）
- 职责：压缩包浏览器（仿可道云 zip 窗口）：头部图标/名称/大小/格式/压缩方式/条目数；工具栏 刷新 + zip 文件名编码切换（UTF-8/GBK/GB18030/Big5/Shift-JIS/EUC-KR/CP936/Windows-1252/ISO-8859-1）+ 7z/rar 密码框 + 解压到当前/解压到…/下载整包；主体=扁平条目本地推导可展开目录树表格（名称/大小/修改时间，行右键菜单：打开/下载/解压到当前/解压到…/属性）；预览弹窗（图片 img / PDF iframe / 文本 pre，单条目流式直读不落盘）；解压到…对话框（同盘目录选择器+密码+编码）。
- 接口：props `{winId, props}`，`{policyId, path, name?, size?, ext?}`；无 emits；派发 `cp-refresh-explorer`。
- 依赖：fsApi.archiveList/archiveRawUrl/archive/list、downloadUrl、useContextMenu（stores/ui）、useToast。
- 关键逻辑：`buildTree()` 把扁平 entries 按 '/' 分段建树（中间段隐含目录），目录优先排序，默认展开第一层；`rows` computed 按 expanded 集平铺。预览：IMG_EXTS 含 ico；TEXT_EXTS 17 种；文本截断阈值 2MB（content-length 或字符数，slice 后提示"文件超过 2MB，仅显示开头部分"）；PDF 直接 iframe rawEntryUrl。解压：`fsApi.archive(policyId,[path],name,true,{password,encoding,mask,dst})` 后台任务（任务中心看进度），mask 语义=目录带尾 '/'（子树保留层级）、文件平铺；目标同名覆盖（对话框文案）。`extractTo(null,{})` 解压整包。
- 异常点：
  - `fmtSize` 用 `1 << 30`：>2GB 文件仍正确（比较运算不受 32 位影响，只是移位字面量），但 RecycleBin 同款写法对 ≥4GB 无 TB 档——显示上限 GB，小瑕疵。
  - 预览文本 fetch 全量 r.text() 后才判断截断——2MB 阈值只截显示不截传输。
  - `onDblClick` 目录只 toggle 展开，caret 无单独点击。
  - 密码/编码改动需手动刷新（@change/@keyup.enter 已绑 load）。

## 10. apps/Notepad.vue（221 行）
- 职责：记事本：textarea 编辑 + Ctrl+S 保存（fsApi.writeText → /api/fs/text，注释：在游客白名单内，受 24h TTL 管理）+ 另存为（选盘+路径，排除 builtin 盘，无扩展名自动补 .txt）+ 分享（公开链接在线阅读；E2E 加密选项）。
- 接口：props `{winId, props}`，`{policyId, path?}`；无 emits；store.setTitle 改窗题；派发 `cp-refresh-explorer`。
- 依赖：fsApi.readText/writeText/policies、shareApi.create、createEncryptedShare（utils/shareEncrypt）、copyText（utils/clipboard）、useWindows、useToast。
- 关键逻辑：分享链接=`location.origin + location.pathname + '#/s/' + token`（E2E 与普通一致）；E2E 走 createEncryptedShare（PBKDF2+AES 客户端加密，密钥=提取码，密码必填至少 4 位）；普通分享 password 可留空（公开）、expireDays 0/1/7/30、remainDownloads:0、allowDownload/previewEnabled true、allowEdit false；另存为后窗口转可编辑并改标题。
- 异常点：`dirty` 只在 input 置 true，保存成功后置 false，无"未保存关闭提醒"。readText 失败→editable=false 只读（如 .md 也可编辑，writeText 通用）。无 TODO。

## 11. apps/Whiteboard.vue（133 行）
- 职责：白板 = Excalidraw（npm 包懒加载 React 全家桶，不进主包），.excalidraw JSON 文件读写。
- 接口：props `{winId, props}`，`{policyId, path}`；Ctrl+S 保存。
- 依赖：react、react-dom/client、@excalidraw/excalidraw（+index.css）、fsApi.readText/writeText。
- 关键逻辑与数据流：打开=readText→JSON.parse→`{elements, appState, files}` 作 initialData（解析失败=空白板）；onChange 记 latest+dirty；保存=`{type:'excalidraw', version:2, source:'cloudpan', ...latest}` writeText 覆盖原文件；派发 cp-refresh-explorer。
- 重要改动痕迹/部署约束（L28-35 注释）：Excalidraw 默认从 esm.sh CDN 拉字体，离线环境报错 → 设 `window.EXCALIDRAW_ASSET_PATH='/excalidraw-assets/'`（public/excalidraw-assets/ 随 dist 嵌入）；**⚠️ 依赖 dist/prod/chunk-*.js 的两处手工补丁，重装 node_modules 后必须重打**：① ASSETS_FALLBACK_URL 常量改 '/excalidraw-assets/'；② 字体候选末项 `new URL(n, ASSETS_FALLBACK_URL)` 改 `new URL(n, jn.normalizeBaseUrl(…))`（相对路径做 URL base 抛 Invalid base URL 导致字体加载全失败）。这是脆弱的构建后补丁，升级 Excalidraw 版本会破。
- 异常点：`UIOptions.canvasActions.loadToClipboard` 在 0.18 类型未收录，`as any` 窄化（注释说明运行时忽略未知项）。两个 onMounted 钩子（加载 + 键盘）并存，正常。

## 12. apps/Flowchart.vue（184 行）
- 职责：流程图 = vendored drawio（/vendor/drawio/），同源 iframe `?embed=1&spin=1&save=1&proto=json&lang=zh&ui=zh`，走 drawio embed JSON postMessage 协议；.drawio 文件本体即 mxfile XML，readText/writeText 读写。
- 接口：props `{winId, props}`，`{policyId, path}`；Ctrl+S；工具栏 保存/重载。
- 关键逻辑：协议注释详尽（L32-38）：宿主→应用 `{action:'load', xml, exportProtocol:1}` / `{action:'export', format:'xml'}`；应用→宿主 `{event:'init'}` / `{event:'load',xml}` / `{event:'save',xml}` / `{event:'export',xml}`。`sendRequest(action,payload,waitEvent,timeout=10s)`  promise 封装（校验 e.origin===location.origin）。onFrameLoad 注册 message 监听：init 后 sendRequest load（autosave:0, keepopen:1, exportProtocol:1）；save/export 事件携带 xml 时统一 onRemoteSave→doSave（drawio 工具栏保存按钮也走本地写盘）。save() 主动 export 请求拿当前 XML（exportPending 标志区分宿主请求与用户保存事件，L118），失败 toast 提示用画布工具栏保存。空文件用内置 DRAWIO_TEMPLATE（mxfile host="CloudPan" version="24.7.7"，pageWidth 850 pageHeight 1100——版本号硬编码，暗示 vendored drawio 24.7.7）。reload() 换 frameSrc 加 `_r=Date.now()` 重建 iframe 并复位 initSent。
- 异常点：只读模式（无 policyId/path）status='只读' 但 iframe 仍加载空文档（frameSrc 未变）——可浏览不可存。`sendRequest` 的 waitEvent 默认等于 action，export 回包 event 也是 'export'，正常。onRemoteSave 在 exportPending 时也置 dirty 并立即写盘——drawio 内部 autosave 关（autosave:0），只有用户/宿主触发才写。

## 13. apps/MindMap.vue（146 行）
- 职责：思维导图 = kalcaddle/mind-map（simple-mind-map），vendored /vendor/mindmap/，同源 iframe host.html 的 takeOverApp 宿主桥。
- 接口：props `{winId, props}`，`{policyId, path}`；Ctrl+S。
- 关键逻辑：host.html 内置 6 个同步回调（getMindMapData/saveMindMapData 等，注释）；takeOver 模式应用不自启动，组件注入 `w.__mmData`（数据）与 `w.__mmOnSave`（保存回调，每次变更触发→latest+dirty）后调 `w.initApp()`（顺序必须：启动时读 getMindMapData）。数据竞态：`dataReady` 标志 + onFrameLoad 100ms 重试（避免 iframe 先于文件读取完成初始化空文档）；`initApp` 未暴露也 100ms 重试。无文件启动（开始菜单）用 MINDMAP_TEMPLATE（root 中心主题 + theme template 'avocado' + layout 'logicalStructure'）——注释：不注入 latest=null 会让应用 destructure 'root' of null 崩溃卡加载态。文件解析失败（如 .xmind 是 zip 容器）→ parseOk=false 只读提示，绝不用模板覆盖原文件。保存=`JSON.stringify(latest, null, 2)` writeText 覆盖 .smm。
- 异常点：MMPWin 类型 `Window & {initApp?, __mmData?, __mmOnSave?}` 手工声明。iframe src 固定无 bust（reload 未提供）。onFrameLoad 递归 setTimeout 无上限（理论上 load 后脚本已就绪）。

## 14. apps/SpeedTest.vue（226 行）
- 职责：网络测速（界面仿 LibreSpeed）：SVG 环形仪表 + RTT + 下载/上传测速。
- 接口：props `{winId, props}`（无数据）；无 emits。
- 依赖：speedtestApi（api/modules：pingUrl/downloadUrl/uploadUrl）。
- 关键逻辑：
  - RTT：10 次 fetch pingUrl（cache no-store），丢弃首次（预热），取中位数。
  - 下载：`speedtestApi.downloadUrl(40 << 20)`（40MB）流式读取累加 bytes；**并发 3 连接**，固定 8s。
  - 上传：payload = `makeRandom(8 << 20)`（8MB，crypto.getRandomValues 分 64KB 块填充——随机数据防压缩，对应后端 rand.Read 修复的用户侧：服务器生成随机数据/客户端发随机数据，避免全零被压缩虚高速率）；循环 POST 直到 8s；**并发 2 连接**。
  - 仪表：150ms tick，EMA(0.75/0.25) 滚动速率；最终值=总字节*8/实际耗时/1e6（Mbps）。
  - guard() 防重入；stopTickers abort 全部 AbortController + clearInterval；onBeforeUnmount 清理。
- 异常点：`measure` 的 `Promise.race([Promise.allSettled(jobs), timeout(8s)])`——8s 到点即算最终值，但 jobs 并未被 abort（stopTickers 在 race 之后调用，会 abort；顺序正确：race 结束→stopTickers abort→finally 里 guard 也调）。streamUpload 的循环在 abort 后 fetch 抛错被 catch 吞掉，正常。ping 失败的一次也计入 rts（catch 忽略但 elapsed 仍 push）——统计口径小瑕疵。gid 用 instance uid 防 SVG 渐变 id 冲突。

## 15. apps/StorageAnalysis.vue（251 行）
- 职责：存储分析：对接 `/api/fs/analysis`（fsApi.analysis(policyId)），四页签=按类型(byType)/按顶层目录(byTopDir)/大文件(largest)/同内容多副本(duplicates)。
- 接口：props `{winId, props}`；无 emits；reveal 打开 explorer 窗口。
- 依赖：fsApi.analysis/policies/dupPurge/remove、type StorageAnalysis/StorageLargestItem/StorageDupGroup（api/modules 导出类型）、fileIcon（apps/explorer/fileIcons，复用图标映射）、useWindows、useUiDialog/useToast。
- 关键逻辑（对照特别要求 1）：
  - truncated 提示（L14-17）：`data.truncated` 时顶部红条"文件数量超出扫描上限，本次统计不完整（结果偏小）"。✔
  - 概览四卡：总占用/文件数(scanned)/最占空间类型(topType=byType[0])/同内容多副本数。
  - 定位（L160-163）：`reveal(path)` 打开 explorer 窗口停在**目标所在目录**（不选中文件本身——"定位"粒度=目录）。✔
  - 删除（L183-193）：大文件行"删除"→confirm→`fsApi.remove(policyId,[path])`（进回收站可还原）→load() 刷新。✔
  - 副本清理：`fsApi.dupPurge(policyId, paths)`（dup-purge 接口，移入回收站可还原）；"保留第一份"=paths.slice(1)；一键整理=全部组 paths.slice(1) 汇总；dup 页签有说明文案（硬链接不占额外空间，清空回收站才释放）。`g.hardLinked` 徽标区分硬链接/独立副本。✔
  - dirRows：空 path 显示"(根目录)"。barW 占比条按 totalBytes。
- 异常点：`fmtBytes` i===0 时不 toFixed（'0 B' 正常）。删除/清理后整表 load() 重扫（analysis 可能慢）。无 TODO。reveal 不高亮目标文件（体验缺口，非 bug）。

## 16. apps/ShareCenter.vue（205 行）
- 职责：「我的共享」：双页签=链接分享（/api/shares，shareApi.mine()）+ 内部共享（/api/usershares，userShareApi.mine()）。
- 接口：props `{winId, props}`；无 emits。
- 依赖：shareApi/userShareApi、useAppState（isAvailable('share')/('usershare') 双功能独立门控，与后端 AppGate 一致）、useUiDialog/useToast、copyText。
- 关键逻辑（对照特别要求 2）：
  - hasPassword 字段：L38 `v-else-if="s.hasPassword"` 显示"需密码"徽标；优先级 encrypted（E2E 加密，lock 图标）> hasPassword > 已过期/次数已用完（off 徽标）。✔
  - 复制链接：`location.origin + location.pathname + '#/s/' + s.token`（copyLinkUrl L125-127，与 Explorer 分享弹窗同构）。✔
  - 过期判断 `expired(s)`：expiresAt < now；剩余次数 <0=不限；浏览/下载计数、创建时间。
  - 门控：shareAvail/ushAvail 均 false 时整页空态提示"管理控制台 → 系统应用"；单侧停用显示对应页签空态。
  - 取消：shareApi.cancel(s.id) / userShareApi.cancel(s.id)，confirm 后执行+loadAll。
  - 内部共享徽标：perm 'rw' 读写/'ro' 只读；targetType==='all' 用 share2 图标否则 user；targetName 展示。
- 异常点：links/ushares 均 any[]（后端字段未建 TS 类型）。无编辑/延期功能（只读管理+取消）。无 TODO。

## 17. apps/RecycleBin.vue（178 行）
- 职责：回收站：列表（fsApi.recycleList）/还原选中（recycleRestore(ids)）/彻底删除（recyclePurge(ids,false)）/清空（recyclePurge([],true)）；双击行=还原单项。
- 接口：props `{winId, props}`；监听 window 事件 `cp-refresh-recycle`（桌面回收站图标右键清空后同步刷新）。
- 依赖：fsApi.recycleList/recycleRestore/recyclePurge、useWindows（setTitle）、useToast/useUiDialog。
- 关键逻辑：勾选 Set<number>；onRowDown：右键未在选区内→单选；左键无 ctrl/shift→单选（**shiftKey 分支存在但无范围选择实现**，shift 点击等价单选——半成品交互）。toggleAll 全选/全不选。
- 异常点：shift 范围选择未实现（L100 判断了 e.shiftKey 却当普通单选处理）。fmt 同 ArchiveViewer 用 `1 << 30`（GB 封顶）。iconOf 本地小映射（image/media/office/archive/file）。

## 18. apps/Calculator.vue（67 行）
- 职责：标准计算器（四则运算，非表达式解析器）。
- 接口：无 props 数据；无 emits。纯本地。
- 关键逻辑：cur/acc/op 模块级变量（非 ref，display/expr 才响应式）；数字/小数点/退格/±/C/CE；操作符链式计算（acc!==null&&op 先 apply）；'÷' 0 → "无法除以零"；结果 `+r.toFixed(10)` 去尾零。
- 异常点：`=` 后 acc/op 清空，再按数字开新算式（正常）；连续按操作符会反复 apply（链式）。无 bug。'−' 是 U+2212 数学减号（键名匹配用同一字符）。

## 19. apps/WallpaperCenter.vue（207 行）
- 职责：壁纸中心三来源：①内置（当前主题 theme.wallpapers，key 形式）②管理员目录（site.wallpaperCatalog，全站，admin 可编辑 JSON：adminApi.settingsSet({wallpaper_catalog})）③我的壁纸（用户 KV `wallpaper_my`，URL 列表）。定时轮换 KV `wallpaper_rotate_min`（0=关，max 1440）。
- 接口：props `{winId, props}`；无 emits；session.setWallpaper(key) 生效。
- 依赖：useSession、resolveTheme（themes/registry）、wallpaperClass/wallpaperProxyUrl（assets/wallpapers）、settingsApi/adminApi。
- 关键逻辑（对照特别要求 7）：
  - URL 壁纸统一 `ext:` 前缀：选中键=`'ext:' + w.url`（管理员目录与我的壁纸同）；`currentName` 对 ext: 取 URL 尾段。ext: 前缀的解析/代理在 assets/wallpapers.ts（wallpaperProxyUrl）——待读该文件确认 /api/fs/wallpaper 同源代理实现。
  - 我的壁纸添加校验 `^https?:\/\//i`；存 KV JSON [{name,url}]。
  - 管理员目录配置：textarea JSON，保存前校验数组；空则存 '[]'；保存后 session.loadSite() 刷新。
  - 内置壁纸缩略图用 CSS class（wallpaperClass），URL 壁纸用 backgroundImage（代理 URL）。
- 异常点：**birdpaper 残留检查**：本文件无任何 birdpaper/ext: 特殊分支硬编码（只有通用 'ext:' 前缀）；manifest 31 项无 birdpaper 的前提下，此处未见残留。但 wallpaperProxyUrl 内部是否有 birdpaper 特判待核 assets/wallpapers.ts。
  - 无壁纸来源清单文件引用（"来源清单"应在 assets/wallpapers 或主题定义）。

## 20. apps/Browser.vue（248 行）
- 职责：内置浏览器（多标签 + 服务端代理加载）。iframe sandbox 隔离（无 allow-same-origin，站点 JS 拿不到本站 Cookie/localStorage），资源经代理 ?pt= 票据鉴权。
- 接口：props `{winId, props}`；`props.props?.url` 外部深链（搜索面板「网页」→ store.open('browser', {url})，onMounted 与 watch 双入口触发 navigate）。无 emits。
- 依赖：browserApi.session（GET /api/browser/session → {pt}）、AppIcon。registry 键 browser（PRELOAD_FIRST 预热）。
- 关键逻辑（pt 票据链路，特别要求 5）：
  - ensurePt(force)：browserApi.session() 取 pt，本地按 25 分钟有效期缓存（票据 30 分钟）；onMounted force=true，失败静默（注释：未登录/功能停用，页面加载会失败，工具栏按钮兜底）。
  - proxyUrl(abs) = `/api/browser/p/${b64url(abs)}?pt=<票据>`——目标绝对 URL 做 base64url 放路径段，pt 走 query；iframe 子资源同样靠 ?pt= 鉴权（L100 注释：不能放真实 JWT）。
  - b64url：btoa(unescape(encodeURIComponent(s))) 后 +/→-_ 去 = 填充（UTF-8 安全）。
  - 周期刷新：60s interval，票据龄 ≥25min 强制换新并重载当前页（重写后的链接里带的是旧 pt）。
  - normalize：http(s) 直通；带点裸域名正则 → 补 https；否则 → 百度搜索 `https://www.baidu.com/s?wd=`（硬编码搜索引擎）。
  - 多标签 BsrTab{id,url,input,src,srcTick,hist[],hi,loading}；导航截断前进栈；iframe `:key="t.id+':'+srcTick"` 重建；sandbox="allow-scripts allow-forms allow-popups allow-modals allow-downloads"；referrerpolicy=no-referrer。
  - quickSites 8 个硬编码站点（百度/必应/维基百科/哔哩哔哩/知乎/GitHub/掘金/阮一峰）。openExternal 开**原始 URL**（绕过代理，代理失败兜底）。
- 异常点：navigate 中 ensurePt 失败静默 return（无 toast，用户无感知原因）；timer 内换新失败忽略下次再试；goHome 清空 hist/hi。无 TODO。

## 21. apps/OfficeEditor.vue（606 行）
- 职责：Office 在线编辑/预览前端，双轨：① ONLYOFFICE Document Server（ds 模式，DocsAPI.DocEditor）② 内置静态预览回退（docx-preview / pptx-preview / xlsx 库 + contenteditable 可编辑表格）。PDF 走 iframe rawSrc。
- 接口：props `{winId, props}`，`{policyId?, path?, name?, ext?, mode?, shareId?, rel?, perm?}`；文件来源双轨：本地盘 vs 共享盘（isShared=!!shareId；canWriteFile=!isShared||perm==='rw'）。
- 依赖：axios、http get/post/put/getToken、rawUrl/downloadUrl/userShareApi(.rawUrl/.dlUrl)/UploadInit 类型、session.site.officeConfigured、TITLEBAR_ACTIONS inject（操作按钮 Teleport 到窗口标题栏，不再占工具条）、动态 import xlsx/docx-preview/pptx-preview。registry 键 officeeditor（PRELOAD_SKIP 不预热）。
- 关键逻辑（特别要求 4，与后端 office.go 协作）：
  - initDs：GET `/office/config?policyId=&path=&mode=edit|view`（共享盘 shareId=&rel=；只读共享强制 view，前端同步传）→ 动态加载 `d.documentServer + '/web-apps/apps/api/documents/api.js'` → `DocsAPI.DocEditor('cp-office-ph-'+winId, {...d.config, events.onError 回退})`。占位符 id 带 winId：多开时 DocsAPI 按 id 挂载，固定 id 会全挂进首个窗口（L26 注释）。
  - officeConfigured 时 DS_EXTS 12 类（docx/doc/odt/rtf/txt/xlsx/xls/ods/csv/pptx/ppt/odp）一律进 ONLYOFFICE（Cloudreve 模式 L507-509 注释：预览与编辑同一套真实编辑器 UI，权限决定 view/edit，**保存回调自动归档旧版本**——即后端 office.go 的 SaveVersion 语义，DS 保存不经前端）。
  - 回退链：initDs 失败或 DS onError → destroyEditor → 按 ext 静态渲染（docx→renderDocx、pptx→renderPptx、xlsx/xls/csv→renderXlsx、pdf→iframe、否则→none 带定制提示：.ppt 旧格式/损坏 pptx/ODF·RTF 需 DS）。
  - 可编辑表格（static 模式）：startEdit 限 300 行 × 100 列（MAX_EDIT_ROWS/COLS，注释：超大表逐格 contenteditable 会卡死），追加 ≤50 空行总量 300 封顶；保存时 fetchBuffer 重读原工作簿（保留其他 sheet 与超范围数据），逐格回写（空→delete、纯数字→{t:'n'}、否则 {t:'s'}），按 ext 导出 xlsx/biff8/csv（csv 加 UTF-8 BOM 防乱码）。
  - 覆盖上传双轨：共享盘 = multipart POST `/shared/<shareId>/upload`（rel=父目录；服务端 CreateFile 截断覆盖，ro 共享由后端 403）；本地盘 = /upload/init → /upload/chunk/<sid>/<i>（Content-Type: octet-stream, timeout:0）→ /upload/complete。**chunkSize 用服务端返回的 initResp.chunkSize**（L309 注释：后端收敛到 [1KB,64MB]，客户端不能假定自己传的值）；**instant===false 显式比较**（L307 注释：TS 真值判断不收窄）。保存后 cacheBust++ 穿透 + renderXlsx 刷新。
  - xlsx 预览 XSS 兜底 sanitizeSheetHtml：白名单 19 个表格类标签（SHEET_ALLOWED_TAGS），属性只留 colspan/rowspan/class，`javascript:|vbscript:|expression\(|url\(` 值与 style 危险值剔除；>2000 行（MAX_PREVIEW_ROWS）截断 + 提示行（临时改 !ref 再还原）。
  - fetchBuffer：axios.get(rawSrc, arraybuffer) + Bearer getToken()（动态 import ../api/http）。rawSrc = rawUrl/userShareApi.rawUrl + '&b='+cacheBust。
- 异常点：
  - L527 `;(window as any).__cpSheetRender = undefined`——该全局在文件内从未被写入，残留清理代码（死代码）。
  - initDs 的 catch 与 onError 回退逻辑整段重复（复制粘贴，维护性问题）。
  - renderDocx 失败静默 mode='none'；renderPptx 失败 console.warn。
  - 编辑模式仅 xlsx/xls/csv 且无 DS 编辑器且 canWriteFile；docx/pptx 无静态编辑能力。

## 22. utils/mediaPrep.ts（192 行）
- 职责：B7 媒体预览边车生成（浏览器端，服务端零 ffmpeg）：视频→逐时刻 seek 取帧 + Worker 拼 sprite PNG + 均匀时间映射（Artplayer thumbnails 格式）；音频→decodeAudioData 降采样波形峰值。边车按 属主+kind+路径+size+mtime 键缓存，文件改写自动失效。只对浏览器端新上传生效（WebDAV/旧文件无），全部失败静默降级。
- 导出：VIDEO_EXT（9 种：mp4,webm,mkv,mov,m4v,avi,ts,flv,wmv）、AUDIO_EXT（12 种）、scheduleMediaSidecar(t)、makeVideoSprite(file)、makeWavePeaks(file)、fetchWave/fetchSprite（播放器侧读）、VideoSpriteMeta/WaveMeta/SpriteInfo 类型。
- 依赖与被依赖：调用方 stores/transfer.ts L478 与 L594（上传完成后调度）；消费方 MediaViewer.vue（fetchWave/fetchSprite）。依赖 api/modules previewUpload/pvUrl。
- 关键逻辑：规模闸门 VIDEO_MAX=4GB、AUDIO_MAX=150MB（L12 注释：JS 移位是 32 位，4<<30 溢出成 0，视频上限用乘法）；串行队列 drain（批量上传防抢解码线程）；视频：metadata 15s 超时、dur<2s 或帧<6 返回 null、帧数 min(60,max(10,round(dur/4)))、单帧 seek 6s 超时、中段失败 break 保留前缀（保持均匀间隔假设，Artplayer 按 dur/n 映射）、sprite.worker.ts module Worker（frames transferable）、SPRITE_COLS=10/CELL 160×90；音频：buckets=min(2000,max(200,duration*2))、每桶绝对值峰值取 max 保留 3 位小数、解码失败（wma/ape）返回 null、AudioContext 即开即 close。
- 异常点：fetchWave 与 fetchSprite 各自 fetch pvUrl(...,'json')——MediaViewer 同曲会发两次相同请求（小浪费）。无 TODO。

## 23. utils/markdown.ts（18 行）
- 职责：renderMD(src)：marked（全局 breaks:true）→ DOMPurify.sanitize（ADD_TAGS: details/summary）。用于公告/记事本分享预览；marked.parse 抛错时退化为 sanitize(src) 纯文本。分享页面向匿名访客必须消毒（注释）。
- 异常点：无。

## 24. utils/ocrQueue.ts（160 行）
- 职责：C2 图片 OCR 入全文检索：上传完成后浏览器端 tesseract.js（wasm 资产全本地 /vendor/tesseract/，零外部请求）识别，结果 POST /fs/ocr（ocrApi.save）存进 B1 索引。队列存 IndexedDB `cp_ocr`（queue/done 两 store，keyPath 'k'），刷新/崩溃后继续；done 游标 = `policyId|vp|size`。设置 KV `image_ocr=off` 可关（disabledCache 模块级缓存）。低优先级：串行 + 空闲调度（requestIdleCallback，兜底 setTimeout 2000ms）。单图 ≤8MB，IMG_EXTS jpg/jpeg/png/webp/bmp。
- 导出：scheduleOcr(t)、resumeOcrQueue()。调用方：transfer.ts L479/L595（上传完成）；shell/usePwaShell.ts L45（桌面启动恢复队列）。
- 关键逻辑：scheduleOcr——刚上传的 blob 只在本会话有效（sessionBlobUrls Map），历史图片暂不补扫（L83 注释）；done 命中或会话内已入队则跳过；任何失败静默（不影响上传主链路）。startOcrQueue——queueStarted 防重入，循环取队首 → runJob → 无论成败出队（L134 注释：防死循环；size 变化会再入队）→ 清 blob。runJob——刷新恢复后 blob 失效则 fetch rawUrl（自带 ?t=）下载原图；worker 常驻复用不 terminate（免 wasm 重载与语言包重取，eng+chi_sim 双语）；**text 非空才 ocrApi.save + 写 done**。
- 异常点：识别文本为空的图片不写 done → 同图再上传（同 size）会重新入队重识别（小瑕疵）；每次入队 idbGetAll('done') 全表扫描（O(n)）。

## 25. utils/viewTransition.ts（31 行）
- 职责：B15 View Transitions API 封装：withViewTransition(update)——startViewTransition 回调内 update + await nextTick；不支持（老 Safari/Firefox）退化为直接更新。vtNavigate(update, dir)——dir='back'/'fwd' 时在 <html> 加 vt-back/vt-fwd 类选择动画（定义于 base.css），finished 后移除；finished.catch(()=>{}) 吞掉打断/跳过。
- 异常点：无。

## 26. 横切发现

### 注册状态与死代码（themes/registry.ts L63-105 APP_LOADERS）
- 已注册在用：notepad/calculator/speedtest/browser/mediaviewer/mediacenter/wallpapers/storage_analysis/pdfbox/photos/officeeditor/archiveviewer/mindmap/whiteboard/flowchart、recycle→RecycleBin.vue、myshares→ShareCenter.vue。
- **未注册（全库无 import，grep 验证）**：
  - apps/ImageViewer.vue——registry L72 注释「imageviewer 已下线：图片打开统一走 picasa（webappLoader）；ImageViewer.vue 保留作回退参照」。
  - apps/PdfReader.vue——现 pdfreader = webappLoader('pdfjs')（web/public/webapps/pdfjs 经 WebAppHost.vue）；PdfReader.vue 无引用。**PdfReader vs PdfBox 区分**：PdfReader=旧版 iframe 官方 pdf.js viewer 壳（已停用），PdfBox=现役服务端 pdfcpu 拆分/合并工具箱，二者非同一功能。
  - apps/ImageEditor.vue——现 imageeditor = webappLoader('tui_image')；ImageEditor.vue 无引用（与 ImageViewer 同命运，但 registry 无逐文件注释说明）。
- PRELOAD_SKIP（不预热）：photopea/cadviewer/whiteboard/mindmap/flowchart/codeeditor/svgeditor/officeeditor/mediaviewer/mediacenter/musicplayer/terminal/archiveviewer/epubreader/emlviewer/imageeditor/admin。PRELOAD_FIRST 优先预热含 photos/wallpapers/browser/calculator/speedtest/myshares/picasa/pdfreader 等。
- webappLoader（registry L46-59）：静态应用自包含 /webapps/<code>/，桥接层 web/public/webapps/_bridge/cloudpan.js ↔ web/src/webapp/bridge.ts；注释记录 defineAsyncComponent 只解包真 ESM default 的坑（L50-52）。

### 调用关系链（已核实）
- mobileBackup：shell/usePwaShell.ts L48-53（桌面启动 startBackupLoop，回调 runBackup→transfer.addFiles 泵）+ apps/SettingsApp.vue L745-818（手动备份：fsApiSupported/pickBackupDir/getBackupHandle/clearBackupDir/runBackup）。Photos.vue 不参与备份链路。
- mediaPrep/ocrQueue：stores/transfer.ts 上传完成回调 L478-479（及 L594-595 另一分支）调用 scheduleMediaSidecar + scheduleOcr；usePwaShell.ts L45 resumeOcrQueue。
- MediaViewer ← MediaCenter（openPlayer/openMedia）、Explorer openFileByType；StorageAnalysis 复用 apps/explorer/fileIcons 的 fileIcon；ShareCenter/Notepad 复制链接同构 origin+pathname+'#/s/'+token。

### 后端 API 对应（本轮核实到的端点）
- fs：GET /fs/analysis?policyId=（modules L80 注释「字段与服务端 handler.StorageAnalysis 响应严格对应」）、POST /fs/dup-purge、GET /fs/pdf/info、POST /fs/pdf/merge、POST /fs/pdf/split、/fs/text（readText/writeText）、/fs/list、/fs/photo-times、/fs/ocr、边车 pvUrl/previewUpload（modules L522-527，404 由调用方降级）。
- speedtest：/api/speedtest/ping?t=、/download?size=&t=、/upload?t=（modules L328 注释：流式接口走 ?t= 令牌直连避免 Bearer 头）。SpeedTest 前端 crypto.getRandomValues 随机 payload 对应后端 rand.Read 修复。
- browser：GET /browser/session → {pt}；代理 /api/browser/p/<b64url>?pt=。
- office：GET /office/config → {documentServer, config}（后端 office.go，ONLYOFFICE Document Server；DS 保存回调后端归档旧版本=SaveVersion）；共享盘覆盖 POST /shared/<id>/upload；userShareApi.rawUrl/dlUrl（/api/shared/<id>/raw?rel=&t=）。
- wallpaper：/api/fs/wallpaper?p=<b64url>&t=（后端 handler/wallpaper.go：SSRF 段检查 + 20MB 上限；wallpapers.ts L27-32 注释解释 CSP img-src 仅 'self' data: blob:，外部 URL 必须走代理防像素外传；未登录 401 → 回落渐变底图；同源相对路径直连不代理）。
- shares：shareApi.mine/cancel（/api/shares）、userShareApi.mine/cancel（/api/usershares）。
- settings KV 清单（本组文件用到的）：media_progress、media_posters、media_playlists、wallpaper_my、wallpaper_rotate_min、mobile_backup、image_ocr、wallpaper_catalog（admin）。

### 壁纸来源清单与 birdpaper 残留（特别要求 7）
- assets/wallpapers.ts：内置 WALLPAPERS 6 项 CSS 渐变（win12/bloom/aurora/midnight/sunset/mint，无版权风险，类名 wp-<key> 定义于 styles.css）。
- ext: 前缀处理：wallpaperClass('ext:*')→'wp-ext'（背景图走 CSS 变量 --wp-ext-url）；applyWallpaperEffect(key) 对 ext: 键设置变量；wallpaperProxyUrl 仅代理 http(s)，同源相对路径直连。
- birdpaper：本组文件与 wallpapers.ts 均无 birdpaper 处理代码；registry.ts L97 与 stores/apps.ts L50 注释「birdpaper（小鸟壁纸）已下线」。✔ 无残留。

### 改动痕迹（注释标记的修复/决策）
- ImageEditor.vue L118-120：toBlob 质量参数位置修复（原写在第 2 位=第 2 参是 MIME，非 PNG/GIF 导出仍是 PNG）。
- MediaCenter.vue L127-129：progress 必须 ref（普通 let 首次求值不建响应式依赖，「继续观看」永远为空）。
- Whiteboard.vue L28-35：Excalidraw 离线字体——window.EXCALIDRAW_ASSET_PATH + dist/prod/chunk-*.js 两处手工补丁（重装 node_modules 必须重打；升级 Excalidraw 会破）。
- mediaPrep.ts L12：4<<30 移位溢出用乘法。
- OfficeEditor.vue L307/L309：instant===false 显式比较；chunkSize 用服务端返回值。
- OfficeEditor.vue L26：DS 占位符 id 带 winId 防多开互挂。
- registry.ts L50-52：webappLoader ESM 解包坑注释。

### 疑点列表（汇总）
1. ImageEditor.vue 翻转按钮 `@click="flipH=!flipH"` 未调 render()，画面不重绘——但该文件未注册（死代码），实际影响为 0。
2. MediaViewer.vue L62 注释「off/auto/sw」与 L65 代码只认 auto/sw：注释与代码轻微矛盾，待对照后端 site.transcodeMode 枚举。
3. Photos.vue L26 空态文案三元两臂相同（死分支/未完成文案）。
4. RecycleBin.vue L100 判断了 e.shiftKey 但无范围选择实现（等价单选，半成品）。
5. OfficeEditor.vue L527 `__cpSheetRender = undefined` 清理一个从未写入的全局（死代码）。
6. MediaViewer 中 fetchWave 与 fetchSprite 重复 fetch 同一 pvUrl json（每曲两次请求）。
7. ocrQueue：识别文本为空的图片不写 done 游标 → 同图重传（同 size）重复入队重识别。
8. ImageViewer.vue / PdfReader.vue / ImageEditor.vue 均未注册且全库无 import（死代码保留；仅 ImageViewer 有 registry 注释说明去向）。
9. SpeedTest：ping 失败的轮次仍计入 RTT 中位数统计（catch 忽略但 elapsed 已 push）。
10. StorageAnalysis：reveal 定位到目标所在目录但不选中/高亮目标文件（体验缺口）。
11. mediaPrep VIDEO_EXT 含 avi/ts/flv/wmv：浏览器多解不了，靠失败静默降级（设计内）。
12. Browser.vue normalize 硬编码百度为默认搜索引擎。
13. mobileBackup 先 markSeen 再上传：上传失败的文件不会自动重试（L140 注释声明为有意取舍，漏的靠手动补）。
14. Photos.vue thumbUrl=rawUrl(...)+'&thumb=1'：依赖 rawUrl 已带查询参数（modules L515 rawUrl 拼 ?t=，成立）。

（报告完）