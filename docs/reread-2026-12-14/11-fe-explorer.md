# 11 · 前端重读报告：apps/explorer 组（Explorer.vue / SharedBrowser.vue / web/src/apps/explorer/）

> 重读日期：2026-12-14。依据：本地镜像磁盘文件（`C:\Users\john-\.dsh\remote-workspaces\wmxjw2r6diw5r`），未访问网络/远程。镜像无 `.git`，无法查看提交历史，「改动痕迹」一节仅以代码注释为证据。
> 行数口径：以 read 工具行号为准（与原始 LF 字节计数一致）。注意 `pwsh Measure-Object -Line` 会跳过空行而偏低（如 Explorer.vue 报 2748，实际 2963），不要用它对账。

## 0. 文件清单（23 个，全部完整读取）

任务书写「24 个文件」，实际目录为 **21 个**（exts.ts 无 spec，FileGrid.vue / FileList.vue 亦无 spec）：

| 文件（web/src/apps/ 下） | 行数 | 角色 |
|---|---|---|
| Explorer.vue | 2963（151,386 B，纯 LF） | 文件资源管理器核心 |
| SharedBrowser.vue | 161 | 「来自他人的共享」浏览应用 |
| explorer/exts.ts | 10 | 扩展名清单（单一事实来源） |
| explorer/FileGrid.vue | 83 | 网格条目（无状态展示组件） |
| explorer/FileList.vue | 77 | 列表行（无状态展示组件） |
| explorer/fileIcons.ts / .spec.ts | 46 / 49 | 扩展名→图标名纯映射 |
| explorer/fileNames.ts / .spec.ts | 66 / 66 | 文件名拆分/重名递增/批量重命名 |
| explorer/highlight.ts / .spec.ts | 36 / 83 | 搜索命中高亮切片 |
| explorer/menus.ts / .spec.ts | 302 / 184 | 右键/下拉菜单纯构建器 |
| explorer/paths.ts / .spec.ts | 17 / 29 | 路径拼接/共享路径解析 |
| explorer/selection.ts / .spec.ts | 56 / 67 | 选择语义纯逻辑 |
| explorer/sortEntries.ts / .spec.ts | 39 / 66 | 排序纯逻辑 |
| explorer/tabs.ts / .spec.ts | 64 / 87 | 多标签页签与前进后退纯逻辑 |
| explorer/virtualWindow.ts / .spec.ts | 78 / 86 | 大目录窗口化渲染纯逻辑 |

## 1. Explorer.vue（2963 行）

### 1.1 职责与总体结构
文件资源管理器应用（桌面窗口内），集：多标签页签、此电脑/多盘侧栏、共享虚拟盘、目录浏览（网格/列表）、搜索（盘内/全局/内容全文）、拖拽移动复制与上传、右键菜单体系、分享（公开链接 E2E 加密/站内用户共享/直链/收集模式）、收藏、标签、属性与版本、批量重命名、压缩打包、离线下载、Office 协作编辑徽章、预览窗格、触屏/移动端语义。

- 模板 L1–约 560；脚本 L564–2750；样式 L2752–2963。
- 模板骨架：L2 `.app-root`（ref=rootEl，@dragover.prevent @drop.prevent=onDrop @contextmenu.stop.prevent=onBlankCtx）→ L3–27 标签条 → L15–19 游客 TTL 提示条 → L20+ 工具栏（后退/前进/上级/刷新/视图切换/上传/新建下拉/搜索框 L50–55 ref=searchInput/全局搜索切换 L56+）→ L129 共享列表项 `store.open('shared',{shareId:s.id},{title:s.name,icon:'share'})` → L185–188 无盘空态 → L192 fileArea（ref，@mousedown=onAreaMouseDown 橡皮筋）→ L193–201 网格（.file-grid :class virtual=virtualGrid，ref=gridEl，@scroll.passive=onViewScroll，vt-pad 上下占位，FileGrid）→ L202–223 列表（table thead 34px 全选框+45% 名称列+setSort ▲▼；tbody vt-row colspan=5）→ L238 `.rubber-band`（boxSel.x/y/w/h）。
- 对话框：L287 `<UploadOptionsDialog v-if="uploadOpts" :count :path :shared="uploadOpts.shared" …>`；L340–385 属性（propShow，含版本恢复）；L387–416 直链（dlShow：dlHours 1/24/168/720/0＝1小时/24小时/7天/30天/永久）；L418–457 站内共享（usShow：usTargetType user/group/all + usPerm ro/rw「可写（上传/新建/删除）」；all 文案「所有注册账号（含以后注册者）都能在『共享』中看到该目录」）；L459–491 离线下载（odShow：odUrl 占位「https://... 或 magnet:?xt=...」、odTasks 状态着色 error=danger/finished=success）；L493–503 重命名（renameShow）；L505–560 批量重命名（brShow：replace/prefix/suffix/seq/case）。
- 预览窗格：previewMode/togglePreview（Alt+P）；selItem 仅单选；anyDialogOpen（L873–874：renameShow||brShow||shareShow||propShow||dlShow||usShow||odShow）；isTextEntry（L877–888：TEXTAREA/contentEditable/文本 INPUT，排除 checkbox/radio/button/submit/reset/file/range/color/hidden/image——「选择类控件不拦快捷键」）。

### 1.2 对外接口
- props：`{ winId: number; props: any }`（props 携带 policyId/path/tabs/activeIdx/torn 等窗口负载；桌面外壳经 store.updateProps 持久化）。
- emits：无（应用组件，由窗口系统托管）。
- 注册：themes/registry.ts 懒加载 `explorer`；windows.ts 清单管理单开/多开。

### 1.3 依赖（imports L564–596）
stores：windows/session/appstate/apps(canUseOffline)/ui(useClipboard,useContextMenu)/transfer(useTransfer,ConflictStrategy)/dialog(useUiDialog,useToast)；`../shell/UploadOptionsDialog.vue`(L571)；api/modules：fsApi,shareApi,officeApi,clipApi,userShareApi,rawUrl,downloadUrl,Policy,FileItem,TaskItem；api/http：get as aget,post as apost（离线下载直用，绕过模块封装）；utils：drop(collectDropFiles),shareEncrypt(createEncryptedShare),clipboard(copyText),viewTransition(withViewTransition),mobile(isMobileLayout,isTouchLayout)；explorer/* 全部 12 个模块（L582–594）；AppIcon(L595)。
被依赖：仅窗口系统/registry 加载；L129 打开 SharedBrowser。

### 1.4 关键逻辑与数据流

**盘与标签状态机**：L603 canOffline=canUseOffline()；L605 canTerminal=admin&&apps.isAvailable('terminal')。L625–653 tabs/activeIdx/activeTab/currentPolicy/path/keyword/globalMode/contentMode（仅 globalMode 有效，随标签持久化）/viewMode（setter 走 withViewTransition，B15 交叉淡化）/history/fwdStack。L657–667 syncTabItems（`t.items && t.itemsPath===t.path` 才复用——防切标签闪现上一标签列表）；addTab（push newTab→activeIdx=末位→清 sel→load）。L668–682 switchTab/closeTab（activeIdxAfterClose；null→store.close(winId) 关整窗）。L684–745 B10 标签拖出成窗/归位：onTabDown（button 0、!isMobileLayout、排除 .t-close、位移阈值 10px、tear-ghost 幽灵）；tearOff/tearHome 经 CustomEvent 跨窗交接（注释：同一 Pinia 之外无共享实例状态）；cloneTab L711 深拷贝 history/fwdStack。L841–844 `watch[tabs,activeIdx] deep → store.updateProps(winId,{tabs,activeIdx})`（桌面外壳重建后原状恢复）。L790–827 onMounted：loadPolicies→恢复 props.tabs（校验 itemsPath/history/fwdStack、clamp activeIdx）否则 props.policyId→addTab 否则 props.path（'C:/docs' 形式按 letter 拆分）否则 addTab(null,'/')；挂 cp-refresh-explorer/cp-refresh-shared/keydown；startEditPoll；bindVirtual。L828–837 onBeforeUnmount 全清理。

**盘加载**：L929–936 `SHARED_POLICY=-1`；sharedPolicyDef={id:-1,name:'共享',type:'shared',…}；loadPolicies=fsApi.policies()+[sharedPolicyDef]（catch→仅共享定义）。L941–963 sharedCtx=computed(/^\/s(\d+)(?:\/(.*))?$/.exec(path))；currentShare=sharedWithMe.find；onSharedDrive；readOnly=group.readOnly&&role!=='admin'；inWritableShare=onSharedDrive&&sharedCtx&&currentShare.perm==='rw'。L965–976 canSharePub/canShareUser（组允许或管理员豁免）。

**目录列表 load() L1046–1085**：aggView→openAggView；onSharedDrive→loadShared；否则 fsApi.list(policyId,path)；竞态防护（tab/wantPath 复查）；syncTabItems 写标签缓存（仅无 keyword）；pendingSelect 自动选中（侧栏文件收藏跳转）；setTitle；catch→items=[]、path='/' 回落；finally 仅本次导航熄 loading。**loadShared() L1088–1128**：path==='/'→sharedWithMe 映射（重名附「（ownerName）」、path='/s'+id、shareId/shareOwner/sharePerm、modTime=createdAt）；否则 userShareApi.list(shareId,rel)→items（path=`/s${shareId}/${relPath}`、sharePerm=d.perm）；catch（共享被取消/失效）→items=[]、path='/'、loadShared()。L1130–1137 refresh()（aggView/keyword 分派+loadStars+loadTags）。L846–855 onRefreshEvent（detail.policyId 匹配或 isChild→refresh）；L857–862 onRefreshShared（shareId 不匹配忽略）。

**虚拟滚动（>300 项）**：virtualWindow.computeWindow 接线。L2449–2450 `virtualGrid = viewMode==='grid' && sortedItems.length > VIRTUAL_THRESHOLD`（=300），virtualList 同理。常量：GRID_ITEM_W=100/GRID_GAP=6/GRID_PAD=12/GRID_ROW_H_FALLBACK=118/LIST_ROW_H_FALLBACK=36/VIEWPORT_FALLBACK=800（注释：兜底常数，首次渲染即窗口化，避免「先全渲染 3000 项再收敛」；真实值 measureView 从 DOM 量得修正）。measureView：grid 列数 `max(1,floor((inner+6)/(100+6)))`、行高=.file-item offsetHeight+6；list 行高=tbody tr:not(.vpad) offsetHeight。gridWin/listWin=computed computeWindow({total,windowed,scrollTop:vwTop,viewportH:vwViewport||800,rowH:vwRowH||118,perRow})；gridItems/listItems=slice(start,end)；padTop/padBottom 经 vt-pad/vpad 占位元素撑总高。注释记录关键坑：容器 border-box，占位 padding 超自身高度会撑高滚动容器（实测 clientHeight 453→38792），故 `.file-grid.virtual{padding-top:0;padding-bottom:0}`，留白全部交给占位元素。onViewScroll L2504 rAF 节流写 vwTop；bindVirtual 用 ResizeObserver（先 disconnect 旧；watch[viewMode,policyId,path] 重绑）；watch items.length→nextTick measureView。样式侧：FileGrid `.file-grid.virtual .file-item{height:112px}`（固定行高是窗口计算前提）、FileList `.file-list.virtual tbody tr{height:36px}`+名称单行省略。

**橡皮筋框选 L2533–2578**：onAreaMouseDown（L2537）：button!==0 return；`closest('.file-item, tr, .dialog-mask, input, button, select, a')` return；!currentPolicy return（此电脑视图无框选）；addMode=e.ctrlKey（base=selSet 副本，否则清空）。画框用**内容坐标**：`sl = sx - rect.left + fileArea.scrollLeft`；命中测试用**视口坐标**：vx1..vy2 与 `area.querySelectorAll('.file-item[data-path], tr[data-path]')` 各项 getBoundingClientRect 相交→dataset.path→hits=base∪命中→selSet。onUp 清理监听、boxSel=null。data-path 属性即命中锚点（FileGrid/FileList 均输出）。

**拖拽**：内部 onItemDrag L1687–1693：`e.dataTransfer.setData('application/x-cp-path', paths.join('\n'))`（Windows 习惯：拖动多选中的某一项整组移动），effectAllowed='move'。onDrop L1877–1895：外部文件→共享盘 !inWritableShare→toast「此共享为只读，不能上传」，否则 sharedUploadFiles；本地盘 readOnly→toast「该用户组为只读，仅可查看和下载」；droppedFiles→startUpload；内部 x-cp-path→startInternalMove(srcs,path.value)。onDropTo L1896–1931（拖到条目上）：**内部拖拽先判**（注释：内部拖拽 items 也非空，先判外部分支会被静默吞掉）；!f.isDir||shared||readOnly→return（静默）；valid=过滤自身/子目录（否则 toast「不能移动到其自身内部」）→startInternalMove。startInternalMove L1932–1947：fsApi.list(dst)（失败按无冲突）→resolveMoveConflicts→fsApi.move(pid,paths,dstDir,overwrite)→toast「已移动 N 项」。resolveMoveConflicts L1950–1978：原地移动先排除（eff=按父目录!==dstDir 过滤）；fileHit→uiDlg.confirm「粘贴：替换文件」（确定→overwrite:true，取消→仅 clean 文件+提示跳过）；dirHit **一律跳过**（无目录覆盖语义）toast「已跳过 N 项（目标已有同名目录）」。剪切/复制粘贴 L1998–2029：同盘 cut→过滤自身/子目录→resolveMoveConflicts→fsApi.move；copy→fsApi.copy（后端自动加序号）；跨盘→fsApi.crossMove/crossCopy（源盘读目标盘写、目录递归、重名加 (1)）；clip.clear()+load。外部拖入 droppedFiles L1812–1838：collectDropFiles→problems console.warn('[CloudPan 拖拽读取失败]')+toast 首条与计数；emptyDirs 逐级 fsApi.mkdir 显式补建（done 集去重，catch 忽略已存在）；`(d.file).__cpRel=d.rel` 保留相对路径。

**右键菜单**：空白区 onBlankCtx L2580–2608→menus.blankMenu({noPolicy,shared,writable:inWritableShare,readOnly,viewGrid,sortMode,hasClip,canOffline,canTerminal,newItems:buildNewItems(),on:{setView,setSort,refresh,paste,sharedMkdir,sharedPickFiles,pickFiles,pickFolder,offline:offlineDlg,terminal:store.open('terminal',…),props:noPolicy?设置:showProps(path)}})。条目 showItemMenu L2610–2655→menus.itemMenu({f,tags:buildTagMenu(f),pdf:(!multi&&!shared&&!readOnly&&ext==='pdf')?{label:'PDF 工具箱',children:buildPdfMenu(f)}:undefined,pdfMerge:multi?buildPdfMergeMenu():undefined,multi,multiCount,shared,writable,readOnly,guest:!!session.isGuest,canSharePub,canShareUser,allowArchive:group.allowArchive,hasClip,on:{open,openWith:buildOpenWith,copyPath,download,share,shareUser,dlink,toggleStar,cut,copy,pasteInto,rename,archive,extract,del,props,sharedMkdir}})。盘卡片→menus.policyMenu。onItemCtx=onItemDown+showItemMenu（右键选择语义由 nextSelection 保证：点已选项保持整组）。

**openWith**：openWith(f,app) L1595–1641：17 应用联合（mediaviewer/notepad/officeeditor/archiveviewer/mindmap/whiteboard/flowchart/imageeditor/pdfreader/picasa/musicplayer/epubreader/codeeditor/svgeditor/emlviewer/photopea/cadviewer）；withList={...f,ext,policyId} 补齐（注释 L1610–1611：列表项自身不带 policyId/shareId，直接展开 f 会丢字段→编辑器 rawUrl(policyId=undefined) 报错「无法在线预览」；共享盘补 shareId/rel/perm）；map 17 项 {title,icon,w,h}→store.open。buildOpenWith L1642–1682：首项「默认程序」=openItem，其余按扩展名+apps.isAvailable 门控。openItem 分发 L1486–1533：目录→同盘 goto/跨盘新开 explorer 窗；fsApi.recentRecord 尽力而为；图片 10 类→picasa（注释：图片查看器已下线，统一 Picasa，list 供翻页）；媒体 9 类→mediaviewer；pdf&&pdf_reader→pdfreader（停用回落 officeeditor 静态预览）；smm/xmind→mindmap；excalidraw→whiteboard；drawio→flowchart；OFFICE_EXTS→officeeditor；TEXT_EXTS||!ext→notepad；eml/mht/mhtml→emlviewer（注释：此前双击落入下载分支）；dxf/dwg→cadviewer；ARCHIVE_EXTS→archiveviewer；否则 downloadUrl。TEXT_EXTS 29 种（L1534）；OFFICE_EXTS=[docx,doc,odt,rtf,xlsx,xls,ods,pptx,ppt,odp,pdf]（L1536，**含 pdf**；csv 默认记事本）。创意文档模板 L1541–1543：MINDMAP_TEMPLATE（avocado/logicalStructure）、WHITEBOARD_TEMPLATE（excalidraw v2 source:'cloudpan'）、DRAWIO_TEMPLATE（mxfile 24.7.7）。

**上传入口（UploadOptionsDialog 已接线，非 WIP）**：startUpload L1728–1750（guard !currentPolicy/onShared/readOnly；transfer.addFiles(pid,parent,files,undefined,strategy)；panel(true)）。工具栏/右键「上传文件…」→onFilePicked L1805–1811→askUpload(files,path)→uploadOpts→模板 L287 UploadOptionsDialog（:shared 区分提示）→onUploadOpts L1758–1771（shared→transfer.addFiles(0,o.path,o.files,c.shareId,strategy)；本地→startUpload(o.files,strategy)）。**拖拽 drop 不弹对话框**，直接用全局默认策略（与 UploadOptionsDialog 注释一致）。共享盘：sharedPickFiles L1849→onSharedFilePicked L1853→askUpload(…,true)→对话框；拖入→sharedUploadFiles L1841–1847→transfer.addFiles(0,c.rel,files,c.shareId)（**无 strategy 参数、不弹框**——与共享盘工具栏入口不对称，见疑点 S9）。注释 L1839–1840：「服务端把落盘属主记为共享创建者（占创建者配额）；大文件不再受单次直传限制」。全 web/src/apps 无 TODO/FIXME/WIP/zcode 标记（grep 0 命中）。

**分享体系**：公开分享 shareSel L2330 附近（单选、非共享盘，否则 toast「共享盘内不能创建分享链接」）；watch shareShow→shareEdit=true；watch shareCollect→强制 shareAllowDl/sharePreview/shareEdit=false（收集模式只进不出，后端 Create 也强制）；doShare：shareEnc→createEncryptedShare({policyId,path,isDir,password},{expireDays,allowDownload,previewEnabled},进度回调)→shareLink=origin+pathname+'#/s/'+token（E2E 本地逐文件加密上传密文，密钥不过服务端）；否则 shareApi.create。站内共享：openUserShareDlg L2231 附近（Promise.all([users(),groups()])；usUsers 过滤自身；默认 user/首个/ro）；shareUserSel（单选+非共享盘+isDir，否则 toast「共享盘内不能再次共享」/「只能共享文件夹」）；sharePolicyRoot（此电脑整盘右键：path:'/'）；doUserShare→userShareApi.create({policyId,path,targetType,targetId:all→0/group→usTargetGroup/user→usTargetUser,perm})。直链：dlinkSel L2406（单选）→genDl L2415（hours 1/24/168/720/0）→copyDl/testDl。

**收藏/标签/属性/版本**：toggleStar L2700 附近（fsApi.starAdd/starRemove）；loadStars L978；标签 TAG_PALETTE 8 色 L1142–1161、loadTags=fsApi.tagList、buildTagMenu（勾选态+新建标签…）；聚合视图 openAggView L1163–1180（tag→fsApi.tagObjects；recent→recentList，映射带自身 policyId）。showProps L2360（fsApi.properties→propData+propShow；版本历史 fileversions list/download/restore）。

**离线下载 L2185–2230**：offlineDlg L2191（清空+loadOdTasks+2s interval）；loadOdTasks L2203–2204=`aget<TaskItem[]>('/offline').slice(0,8)`；addOffline L2206–2209=`apost('/offline',{policyId:currentPolicy.value.id,dest:path.value,url:odUrl.value,name:odName.value||undefined})`；odTaskName=JSON.parse(t.props)→rtName||name||url；odStatus={queued:'排队中',processing:'下载中',finished:'完成',error:'失败',canceled:'已取消'}。

**轮询 pollEditing（Office 编辑徽章）L1545–1593**：editing ref<Record<path,'张三、李四'>>；EDIT_EXTS=OFFICE_EXTS 去 pdf（pdf 不进 DS 协作）；**editPollPaths=渲染窗口（virtualGrid?gridItems:virtualList?listItems:sortedItems）+selPaths 去重**（注释：降载——以前全目录批量上报，万级目录=万级条目 POST）；officeApi.statusBatch（共享盘 {key,shareId,rel}，否则 {key,policyId,path}）；合并语义：保留旧徽章防滚动忽隐忽现、清除已不在目录的键；catch 保留上次结果；startEditPoll 30s interval；watch vwTop→300ms 防抖补查（滚动停下）。展示：FileGrid .editing-dot 绿点（title=协作者名单）、FileList .editing-badge「编辑中」。

**搜索 L1296–1365**：doSearch 带 searchSeq 竞态防护；共享盘→toast「共享盘暂不支持搜索」+清 keyword；globalMode&&contentMode→fsApi.searchContent（懒索引，返回 {items,partial,note}，partial&&note→toast；映射含 snippet→FileList .fn-snip）；globalMode→fsApi.globalSearch；否则 fsApi.search(policyId,keyword,path)（后端返回完整虚拟路径含子目录，不可用「当前路径+文件名」覆盖）。watch(keyword) 300ms 防抖，清空→searching 则 load() 恢复。searchSkel 延迟 150ms 显示骨架（注释：本地搜索太快，一闪而过比没有更糟）。高亮：nameParts L1289–1294=`searching ? splitHighlight(name,keyword) : [{t:name,hit:false}]`（非搜索态同一模板零影响；按片段渲染 <mark>，不做 v-html）。

**键盘 L890–925**：仅激活窗口响应（store.activeId===props.winId）；F2 重命名；Delete/Ctrl+D 删除；F5 刷新；Esc 清选；Ctrl+A/C/X/V/F；Ctrl+Shift+N 新建文件夹；Alt+P 预览；Alt+Enter 属性（必须排在 Enter 之前，其 key 也是 Enter）；Enter 打开最后选中项；Backspace 上级；Alt+←/→ 后退/前进。

**触屏/移动 L1367–1454**：onItemDown 触屏分支——单击未选中→选中；再点已选中→tapOpenPending（抬手才真正打开，避免长按调菜单时先被打开）；长按 500ms→右键菜单（位移>8px/抬手取消；selSet>1 不弹菜单保批量语义）。onItemOpen 吞掉触屏双击（isTouchLayout&&isMobileLayout→return，防多开应用开出第二窗口）。onDriveTap/onSharedTap 触屏单击打开。

**其它**：usagePct（totalBytes<=0→-1；注释：修复旧版硬编码 10GB 误红）；driveBarStyle（width=(pct<0?3:max(3,pct))%）；TB=2**40（注释：JS 1<<40 回绕成 256）；thumbUrl=rawUrl(...)+'&thumb=1'（服务端 480px 小图磁盘缓存）；isThumb 共享盘一律 false（无真实 policyId，回退图标）；批量重命名 L2141–2183（brPreview seen 集查重→「与另一项重名」；brSeqFmt 默认 '_{n:2}'；doBatchRename 串行、brDone 计数、「第 N 项失败：」）；archiveSel L2082（单选→fsApi.archive(format?)）；extractSel L2658（isExtractable 门控）。样式：L2752–2963（exp-tabs active::before 2.5px 主题渐变指示条；drive-card Win11 标准；rubber-band；vt-pad/vpad pointer-events:none；sb-pill；theme-macos .exp-side 45% 透明 vibrancy；theme-deepin 圆角）。

### 1.5 异常点（本文件）
1. **L2963 `/* ZTESTMARKERQWX 9f3a */`**：`</style>` 之后、任何块之外的遗留测试标记（死代码，全 web/src 唯一命中）。
2. OFFICE_EXTS 含 'pdf'（L1536）是双刃剑：openItem 里 pdf 被前面分支截走无碍，但 pollEditing 必须手动剔除 pdf（EDIT_EXTS）、buildOpenWith 里 pdf 会同时出现「PDF 阅读器」和「Office 编辑器」——依赖约定而非结构保证。
3. 共享盘拖入上传（sharedUploadFiles）不弹 UploadOptionsDialog 而工具栏入口弹——同名策略体验不一致（设计如此亦可，但无注释说明）。
4. onDropTo 对共享盘/只读/目录外目标静默 return（无 toast），onDrop 却有 toast——反馈不一致（小）。
5. load() catch 静默回落根目录（items=[]、path='/'），无 toast（loadShared 的 catch 有 toast）——盘列表失败时用户只见「空目录」。

## 2. SharedBrowser.vue（161 行）

### 2.1 职责与接口
「来自他人的共享」只读/可写浏览应用。注册：themes/registry.ts:100 `shared: () => import('../apps/SharedBrowser.vue')`；stores/apps.ts:65 `{ id:'shared', name:'来自他人的共享', icon:'share', w:900, h:600, pinned:true, feature:'usershare' }`；由 Explorer.vue:129 `store.open('shared',{shareId:s.id},{title:s.name,icon:'share'})` 打开；registry.ts:131 出现于某清单（应用门/单开清单）；DeepinLauncher.vue:81 系统应用清单。
props `{winId:number; props:any}`；shareId=props.props?.shareId||0（L61——缺失时打到 /shared/0/* 得 404 toast，无前置防护）。无 emits。无 `<style>` 块（样式全局）。

### 2.2 结构与数据流
工具栏：back(:disabled=!canBack)/up(:disabled=!rel→goto(''))/refresh=load；面包屑 info.name||'他人共享'+segs（rel.split('/').filter(Boolean)）点击 goto(segs.slice(0,i+1).join('/'))。权限条：.ac-tag `info.perm==='rw'?'可写共享':'只读共享'`；「来自 {{info.owner}}（{{info.ownerName}}）」；rw 才显示 新建文件夹/上传/删除(:disabled=!sel.length)。主体 .file-grid **全量渲染**（无虚拟化）：v-for :key=f.relPath，click=clickItem（ctrl 切换/否则单选）、dblclick=openItem、contextmenu=onCtx。状态栏：名称+rel/N 个项目/已选 N 项。
onMounted L76–80：userShareApi.info(shareId)→info（catch toast）；load()；挂 cp-refresh-shared（onRefreshShared L73–75：shareId 匹配→load）；onBeforeUnmount 摘除。load L83–89：sel=[]→userShareApi.list(shareId,rel)→items（catch toast+items=[]；**无竞态防护**）。goto L90–94：history.push(rel)→rel=p→load；back L95–99：history.pop()→load（无前进栈；history 无上限）。openItem L105–113：isDir→goto；预览清单 [png,jpg,jpeg,gif,webp,svg,bmp]+[mp4,webm,mp3,wav,ogg,flac,m4a]+pdf→window.open(userShareApi.rawUrl(shareId,relPath))；否则 dlUrl。newFolder L123–127：uiDlg.prompt→userShareApi.mkdir(shareId,rel,name)→load。delSel L145–148：uiDlg.confirm danger→userShareApi.del(shareId,sel)→清 sel+load。onCtx L149–160：未选中→先选中；菜单=[打开(目录)/预览-下载(文件)、下载(dlUrl)]+rw&&(分隔线、删除 danger→delSel)；ctx.show。

### 2.3 上传接线（owner_id 语义）
onFilePicked L131–135（input.value='' 重置）→uploadOpts{count,path:rel,files}→UploadOptionsDialog L41–42（:default-strategy="transfer.prefs.conflict"，**未传 :shared**）→onUploadOpts L136–144：`transfer.addFiles(0, o.path, o.files, shareId, strategy)`+panel(true)+toast。注释：「走统一上传泵：分片 + 秒传 + 断点续传 + 重试 + 进度面板（大文件不再受单次直传限制）」——即从 userShareApi.upload 单次直传迁移到分片泵。第 4 参 shareId 经 stores/transfer.ts:208 `addFiles(policyId,parent,files,shareId?,strategy?)` 路由 init 到 `/shared/:id/upload/init`；后端 UserShareHandler.UploadInit（usershare.go L516）以 `owner=userOfID(sh.OwnerID)`（L590）为落盘属主，ownerQuotaPrecheck（L600，注释 L629：配额按共享创建者判定）并按 `InitUpload(x.user.ID, sh.OwnerID, sh.PolicyID, …)`（L603）记操作者+属主双 id——与前端注释「服务端把落盘属主记为共享创建者（占创建者配额）」一致。policyId 传 0 为占位（服务端以 shareId 优先）。

### 2.4 异常点（本文件）
1. **canBack 永假 bug（实锤）**：L66 `const history: string[] = []` 是**普通数组（非响应式）**，L70 `canBack=computed(()=>history.length>0)` 无响应式依赖→求值一次后永不失效→返回按钮自挂载起恒 disabled（goto/back 改的是裸数组，不触发任何 computed 失效）。
2. iconOf L114–122 为**内联本地映射**（folder/image/media/office/archive/file），未消费 explorer/fileIcons.fileIcon——smm/excalidraw/drawio/dxf/dwg/exe 在此全部显示通用 file 图标，与全局「唯一一份映射」相悖，且存在漂移风险（archive 清单 ['zip','rar','7z','tar','gz'] 与 fileIcons 通用分支一致，属复制）。
3. openItem 预览清单比 Explorer.openSharedItem 窄：缺 ico/mkv/mov（Explorer 有）——同类文件此处走下载。
4. 与 Explorer 的功能差距（部分或为有意简化）：无虚拟化（大共享目录全量渲染）、无拖拽上传（.app-root 无 drop 处理）、无键盘快捷键、无框选、无搜索、load 无竞态防护、history 无 60 上限。
5. UploadOptionsDialog 未传 :shared（Explorer 传了）——对话框提示文案按非共享显示（外观小问题）。
6. shareId 缺省 0 时直接请求 /shared/0/*（无友好报错）。

## 3. apps/explorer/ 纯逻辑模块（21 文件）

设计模式统一：**从 Explorer.vue 抽出的纯函数 + vitest spec**，组件（FileGrid/FileList）保持无状态、解析器经 props 注入。

### 3.1 exts.ts（10 行，无 spec）
单一事实来源注释：「图标映射与预览判定共用同一份」。`ARCHIVE_EXTS=['zip','7z','rar','tar','tgz','tbz2','txz']`（可在线浏览/解压、含目录表；单独 .gz/.bz2/.xz 无目录表不可浏览，仍走下载/解压）；`IMG_EXTS=['png','jpg','jpeg','gif','webp','bmp','svg']`（可缩略图；注释「svg 除外由服务端按类型处理」措辞含糊——svg 在清单内）。注意：TEXT_EXTS/OFFICE_EXTS 在 Explorer.vue 内部而非此处，exts.ts 并非全部扩展名清单的单一来源。被 fileIcons.ts、Explorer.vue 消费。

### 3.2 fileIcons.ts（46 行）+ spec（49 行）
`fileIcon(f: IconEntry{isDir:boolean; ext?:string}, osTheme: string): string`。win12 分支（Windows 风格）：folder→fileFolder；doc/docx→fileWord；xls/xlsx→fileExcel；ppt/pptx→filePpt；pdf→filePdf；smm/xmind→fileMindmap；excalidraw→fileWhiteboard；drawio→fileFlowchart；ARCHIVE_EXTS→fileZip；图片 8 类（含 ico）→fileImg；dxf/dwg→cad；视频 5 类（mp4,webm,mkv,avi,mov）→**'fileVidio'**（拼写疑点，疑点 S8）；音频 5 类→fileMusic；exe/msi/bat/ps1→fileExe；文本 21 类→fileTxt；回落 'file'。通用分支（macos/deepin 等）：folder→folder；图片→image；视频/音频→media；dxf/dwg→cad；office 7 类→office；archive ['zip','rar','7z','tar','gz']→archive（**与 win12 不同集**：含 gz、不含 tgz/tbz2/txz——头注释「注意既有差异，抽取时原样保留」，spec 钉住「既有差异，勿『顺手统一』」）；创意文档→mindmap/whiteboard/flowchart；回落 'file'。
**唯一事实来源核查（任务问题 6）：成立，但有一处例外。** 消费方：Explorer.vue:586、shell/GlobalSearchPanel.vue:85、apps/StorageAnalysis.vue:103、themes/windows/WinSearchWin.vue:84（其 L100 注释「文件类型 → 图标名：统一走 explorer/fileIcons（唯一一份映射）+ AppIcon 分发」）——**WinSearchWin 已改为消费它 ✓**。例外：SharedBrowser.vue 用内联 iconOf（见 2.4-2）。
spec 覆盖：win12 文件夹/Office 家族/zip 族（tgz、txz→fileZip；gz→file「通用分支才认 gz」）/大小写不敏感（PNG→fileImg）/未知回落；通用分支各映射+gz→archive；创意文档；回落。

### 3.3 fileNames.ts（66 行）+ spec（66 行）
`splitName(name):{base,ext}`——lastIndexOf('.')；i<=0 不拆（'README'、'.bashrc' 隐藏文件；'a.'→ext='.'）。`uniqueName(base,ext,existing:Iterable<string>)`——Windows 同款「新建文件夹 (2)」递增（空格+括号，扩展名在序号后）。`batchRename(name,index,o)`：mode replace（find 空→原名；`base.split(find).join(repl||'')+ext`——字面量全量替换、无正则注入面；repl 空=删除匹配）/prefix（text+整名**含扩展名**）/suffix（base+text+ext；text 空→原名）/seq（fmt 默认 '{n}'；`/\{n(?::(\d+))?\}/` 补零位数**只取自模板**；`name.replace(/\{n(?::\d+)?\}/g,num)` 文件名内所有 {n} 替换为同一序号；index 从 0→显示 index+1）/case（lower/upper 整名；lowername/uppername 只改主名保留扩展名）。类型：BatchRenameMode='replace'|'prefix'|'suffix'|'seq'|'case'；BatchRenameCase='lower'|'upper'|'lowername'|'uppername'。
spec 亮点：'a{n:3}{n}.txt' idx9 fmt'{n}'→'a1010.txt'、fmt'{n:3}'→'a010010.txt'（钉住补零只看模板）。Explorer 消费：newItem 重名递增、批量重命名对话框。

### 3.4 highlight.ts（36 行）+ spec（83 行）
`splitHighlight(text,keyword): HLPart[]{t:string;hit:boolean}`——kw=trim+toLowerCase；空 kw/空文本/无命中→`[{t:src,hit:false}]` 单片段（调用方无条件按片段渲染，非搜索态零额外 DOM）；indexOf 循环多次命中；**不变式：片段拼接===原文**（头注释：渲染侧按片段拼 <mark>，不做 v-html——文件名用户可控，拼 HTML 字符串等于开注入口子）。注释「大小写不敏感（ASCII 范围内）」实际 toLowerCase 为全 Unicode（中文命中有 spec 钉住）——注释口径偏窄（小瑕疵）。
spec：不命中/命中位置（开头/中间/结尾/整段/多次）/大小写保留原文/关键词更长/中文/不变式 12 例（含正则特殊字符 `$^.*+?[]{}()|\`、emoji、tar.gz）。Explorer 消费：nameParts（仅搜索态）。

### 3.5 paths.ts（17 行）+ spec（29 行）
`joinPath(a,b)=(a==='/'?'':a)+'/'+b`（根不产生双斜杠；''→'/a'）。`sharedPathParse(p):{shareId:number;rel:string}|null`——`/^\/s(\d+)(?:\/(.*))?$/`；编码约定（与 SHARED_POLICY 一致）：'/'=共享根（共享给我列表）、'/s{id}'=某共享根、'/s{id}/x'=共享内相对路径；非共享→null（调用方据此判断是否走 /shared/:id/* 端点）。spec：'/','/docs','/s','/sabc'→null；'/s12'→{12,''}；'/s12/a/b.txt'→rel 'a/b.txt'；'/s7/'→{7,''}。疑点 S12：'/s7/a/'→rel='a/'（尾斜杠保留），joinPath 不防御尾斜杠输入（现有调用点不构造此类路径，防御性缺口）。

### 3.6 selection.ts（56 行）+ spec（67 行）
`nextSelection(cur:ReadonlySet<string>, ordered:readonly string[], clicked:SelectClick{path;button?;ctrlKey?;shiftKey?}): Set<string>|null`——**返回 null=「无需变更」**：button===2（右键）：已选中→null（保持整组，右键菜单作用于整组），未选中→单选它；ctrlKey：切换；shiftKey&&cur.size：锚点=Array.from(cur) **最后一项**（插入顺序），ordered.indexOf 取 [min,max] 区间 slice(a,b+1)；其余：单选。`toggleInSet(cur,path)`（Win11 叠加勾选）；`isAllSelected(ordered,cur)`（空列表→false——防全选框在空目录显示勾选）。spec 全分支覆盖（含反向 shift、多选锚点、无选中 shift 退化单选）。

### 3.7 sortEntries.ts（39 行）+ spec（66 行）
SortMode='name'|'size'|'modTime'|'type'；SortDir='asc'|'desc'；SortableEntry{name;isDir;size;modTime;ext?}（FileItem 天然满足）。`nextSort(cur,clicked)`：同列翻转方向、换列重置升序。`sortEntries<T>(items,mode,dir):T[]`：`[...items].sort` 纯不改入参；**文件夹恒在前**（a.isDir!==b.isDir→a.isDir?-1:1，不随升降序反转——Windows 语义，方向只作用于同类内部）；size/modTime 数值差；type：`(a.ext||'').localeCompare(b.ext||'') || a.name.localeCompare(b.name,'zh-CN')`（同扩展名回落名称防随机）；默认名称 localeCompare('zh-CN')；返回 r*k。spec：目录恒前（asc/desc 双向）、zh-CN、size/modTime、type 回落、不改入参+确定性+空数组、nextSort。Explorer 消费：sortedItems computed + setSort。

### 3.8 tabs.ts（64 行）+ spec（87 行）
**多标签页签纯逻辑（任务问题 4）：是。** `ExplorerTab{policyId:number|null; path; keyword; globalMode; contentMode(false=按文件名/true=按内容懒索引); viewMode:'grid'|'list'; history:string[]; fwdStack:string[]; items?:unknown[]; itemsPath?:string}`——items/itemsPath 为标签级列表缓存，注释「切换/新建标签时即时恢复本标签内容，不再闪现上一标签的列表或空帧（**2026-10-27 闪屏反馈**）」（改动痕迹）。`newTab(policyId=null,path='/')`（默认大图标视图、无搜索、无历史）。`activeIdxAfterClose(postLength,closed,activeIdx):number|null`——参数为「已移除该项后」的长度：postLength<=0→null（调用方关窗）；closed<activeIdx→activeIdx-1；closed===activeIdx&&activeIdx>=postLength→postLength-1；否则 activeIdx。`recordHistory(history,fwdStack,p)`：push；>60 shift（**上限 60**）；清空 fwdStack。`backTarget(history,current)`：while 栈顶===current 先 pop（注释：否则第一次按后退会原地不动）；空→null（此时不应改动前进栈）；pop。`fwdTarget(fwdStack)`：pop 或 null。`parentPath(p)`：`p.slice(0,p.lastIndexOf('/'))||'/'`（根仍返回根，调用方自行短路免重复入栈）。
spec 覆盖全部分支（含 60 上限 h[0]==='/1'、back 跳栈顶）。**疑点 S9：tabs.spec.ts L6–10 `expect(newTab(null)).toEqual({policyId,path,keyword,globalMode,viewMode,history,fwdStack})` 期望对象缺 `contentMode:false` 字段**——vitest toEqual 不忽略已定义的 false 与缺失之差，该用例在当前实现下应失败（spec 未随 contentMode 字段加入而更新；静态判断，未运行测试验证）。

### 3.9 virtualWindow.ts（78 行）+ spec（86 行）
**窗口化算法与退回全量条件（任务问题 3）**。`VIRTUAL_THRESHOLD=300`；`VIRTUAL_OVERSCAN=2`。背景注释（实测）：3000 项目录一次渲染 3000 个 DOM 条目——首次约 1.2s、之后每次点选/框选重刷全部约 +90~150ms、线性增长；窗口化只渲染视口行+overscan，上下占位撑总高，「滚动位置、框选坐标（都基于视口坐标）语义完全不变」；「只在总数超过阈值时启用：普通目录仍走全量渲染，渲染结果与样式一个像素都不变，把改动风险关在大目录里」。
`computeWindow(o: WindowInput{total;windowed?;scrollTop?;viewportH?;rowH?;perRow?;overscan?;threshold?}): WindowRange{start;end;padTop;padBottom}`：
- 退回全量 FULL(total)={0,total,0,0} 的条件：`!windowed`；`total<=threshold(??300)`（阈值本身也全量）；`rowH<=0/缺失` 或 `viewportH<=0/缺失`（「算不出来就老实全渲染，不会出现空白」）。
- 算法：total=max(0,floor||0)；perRow=max(1,floor||1)（非法 0/负→1）；rows=ceil(total/perRow)；overscan=max(0,floor??2)；maxTop=max(0,rows*rowH-viewportH)；top=clamp(scrollTop,0,maxTop)（注释：切目录后容器可能残留旧滚动值）；firstRow=max(0,floor(top/rowH)-overscan)；lastRow=min(rows,ceil((top+viewportH)/rowH)+overscan)；start=firstRow*perRow；end=min(total,lastRow*perRow)；padTop=firstRow*rowH；padBottom=(rows-lastRow)*rowH。
spec：四类退回全量；顶部 overscan 下缓冲；中部「上占位+渲染高度+下占位=总高」不变式（300×108）；区间不越界且非空（scrollTop 0/108/5000/32000/999999）；底部 padBottom=0；滚动值钳制（999999/-50）；列表视图 perRow=1；perRow=0 按 1。Explorer 接线见 1.4 虚拟滚动节。

### 3.10 menus.ts（302 行）+ spec（184 行）
**菜单生成器纯构建器（任务问题 2）**：头注释「只负责『菜单长什么样』，不碰任何 store/接口。状态与动作回调全部由调用方传入，每条菜单的显隐/禁用逻辑因此可以脱离 Vue 组件做单元测试」。导入 type MenuItem（stores/ui）、type SortMode（sortEntries）。导出**六个**函数（任务书说五个，另有 archiveFormatItems）：

- `newEntries(o:{mindmap;whiteboard;flowchart;onNew:(kind:'folder'|'text'|'mindmap'|'whiteboard'|'flowchart')=>void})`：文件夹/文本文档恒在；思维导图/白板/流程图按系统功能开关显隐。
- `archiveFormatItems(o:{on:{archive:(format?)=>void}})`（A11 级联；注释：格式集合与后端 archiveFormatOf 可创建的归档一致，bzip2/xz 仅支持解压）：自定义名称…(archive())/分隔线/ZIP/TAR.GZ/TAR。
- `blankMenu(o:BlankMenuOpts{noPolicy;shared;writable;readOnly;viewGrid;sortMode;hasClip;canOffline;canTerminal;newItems;on:{setView;setSort;refresh;paste;sharedMkdir;sharedPickFiles;pickFiles;pickFolder;offline;terminal;props}})`：
  - noPolicy（未打开任何盘）→[查看(viewChildren),刷新,分隔线,粘贴(**恒 disabled**),分隔线,属性]（属性进系统设置）；
  - shared→基础[查看,排序方式,刷新,分隔线]后：writable 追加[新建文件夹→sharedMkdir,上传文件…→sharedPickFiles,分隔线]并 return；只读共享到刷新后分隔线为止；
  - 普通盘→基础后追加[粘贴(disabled:!hasClip||readOnly),分隔线,新建(disabled:readOnly,children:newItems),上传(disabled:readOnly,children=[上传文件…,上传文件夹…]),canOffline&&离线下载到此,canTerminal&&在终端中打开,分隔线,属性]。viewChildren=[大图标(checked:viewGrid),详细信息(checked:!viewGrid)]；排序子菜单 SORT_LABEL={name:名称,size:大小,modTime:修改时间,type:类型}，checked 跟随 sortMode。
- `isExtractable(ext?,name?):boolean`：`ext?.toLowerCase()==='zip' || /\.(tar|tgz|tbz2|gz)$/i.test(name||'')`。spec 钉住 rar=false（rar 可浏览不可在线解压）。疑点 S7：与 exts.ARCHIVE_EXTS 口径不一致（txz/7z/rar 不可解压、gz 可解压但不可浏览）——部分有意（后端能力）但 txz 缺口无注释说明。
- `itemMenu(o:ItemMenuOpts{f:ItemMenuTarget{isDir;starred?;path;ext?;name?};tags?;pdf?;pdfMerge?;multi;multiCount;shared;writable;readOnly;guest;canSharePub;canShareUser;allowArchive;hasClip;on:{open;openWith;copyPath;download;share;shareUser;dlink;toggleStar;cut;copy;pasteInto;rename;archive;extract;del;props;sharedMkdir}})`：
  - shared→[打开(目录)/预览-打开(文件),复制路径,下载 (zip)/(下载)]；writable 追加[分隔线,新建文件夹(**仅目录**),删除(danger)]；
  - multi→[下载 N 项,剪切(readOnly 禁用),复制(readOnly 禁用),分隔线,标签?(children),pdfMerge?,压缩打包?(allowArchive,children:archiveFormatItems),删除(danger,readOnly 禁用),分隔线,属性]（Windows：只保留批量操作；无分享/收藏/重命名/打开方式）；
  - 单选目录→[打开,复制路径,下载 (zip),canSharePub&&分享(icon **share2**),canShareUser&&共享…(icon user),分隔线,收藏(非 guest),标签?,剪切,复制,粘贴到内部(disabled:!hasClip||readOnly),重命名(readOnly 禁用),分隔线,压缩打包?,删除,分隔线,属性]；
  - 单选文件→[打开,打开方式(children:on.openWith()),复制路径,下载,canSharePub&&分享(icon **share**),提取直链→dlink,分隔线,收藏,标签?,PDF 工具箱?,剪切,复制,重命名,分隔线,解压到当前目录?(isExtractable&&allowArchive,readOnly 禁用),压缩打包?,删除,分隔线,属性]。
  - starItem：`{label:starred?'取消收藏':'收藏到快速访问', icon:starred?'star':'starFill'}`——疑点 S6：已收藏显示 'star'、未收藏显示 'starFill'，疑似反转（或「显示点击后目标状态」的设计意图；spec 只测 label 未测 icon）。guest 注释：游客为共享账号，收藏是共享状态，入口隐藏（后端 GuestReadOnly 兜底）。
- `policyMenu(o:{isAdmin;canShareUser;canTerminal;on:{open;shareRoot;terminal;admin}})`：[打开]+canShareUser&&共享整个磁盘…（注释：把该磁盘根目录含全部子目录共享给指定用户/组/所有人）+canTerminal&&在终端中打开+isAdmin&&[分隔线,管理存储]。
spec（184 行）：blankOver/itemOver 工厂；newEntries 显隐+onNew 参数；blankMenu 各分支标签序列逐字断言（noPolicy [查看,刷新,粘贴,属性]；普通 [查看,排序方式,刷新,粘贴,新建,上传,属性]；可写共享 [查看,排序方式,刷新,新建文件夹,上传文件…]+尾分隔线；只读共享 [查看,排序方式,刷新]+尾分隔线；离线/终端在分隔线前）；itemMenu 共享/可写共享/多选/目录 13 项/游客/解压门控/分享图标 share vs share2；policyMenu；isExtractable（zip/ZIP/a.tar.gz/tgz/tbz2/tar true；txt/rar false）。

### 3.11 FileGrid.vue（83 行，无 spec）/ FileList.vue（77 行，无 spec）
两者均为**无状态展示组件**（注释：「只负责『一个条目/一行长什么样』；容器/滚动/占位/橡皮筋都在 Explorer」；「解析器由父组件注入：状态源都在 Explorer」；条目级样式随条目搬——父 scoped 跨组件够不着；基础布局在全局 base.css）。

**FileGrid props**：`items:FileItem[]; selSet:Set<string>; editing:Record<string,string>; iconOf:(f)=>string; isThumb:(f)=>boolean; thumbUrl:(f)=>string; nameParts:(name)=>{t;hit}[]; tagColor?:(id)=>string; tagName?:(id)=>string`。**emits 7 种**：item-down(f,ev:MouseEvent)/item-open(f)/item-ctx(f,ev)/item-drag(f,ev:DragEvent)/item-drop(f,ev)/check-toggle(f)/item-up(f,ev:PointerEvent)。模板要点：`v-for :key="f.path + (f.letter || '')"`（跨盘同名 key 修正）；.file-item :data-path（橡皮筋命中锚点）draggable；Win11 叠加复选框 .f-check（opacity 0→hover/selected 显示；@mousedown.stop.prevent+@click.stop）；.g-badge（f.letter 盘字母角标，绝对定位主题渐变）；.f-ico（img.f-thumb 52px 或 AppIcon 46）；.f-name（editing→.editing-dot 绿点 title=协作者名单；nameParts→`<mark v-if="p.hit">`）；.f-tags（绝对定位左下 6px 圆点，注释：不参与布局，窗口化固定行高不受影响）。样式：`.file-grid.virtual .file-item{height:112px}`（注释：112=12+10 内边距+46 图标+8 间距+两行 12px×1.35 名称+2 边框，取整留余——固定行高是窗口计算前提；普通目录不套用）。**无 starred 收藏标识**（疑点 S5）。

**FileList props**：`items; selSet; editing; iconOf; nameParts; fmt:(n)=>string; fmtTime:(ms)=>string; tagColor?; tagName?`；同 7 种 emits。模板：`tr :key="f.path"`（**无 letter 后缀，与 FileGrid 不一致**——疑点 S4：跨盘搜索结果同 path 重复 key 风险）；td1 34px 复选框（常显）；td2 名称（AppIcon 19+span.fn-nm nameParts mark+span.f-tags 行内圆点+span.fn-snip snippet 内容检索摘要单行省略 title=全文+span.editing-badge「编辑中」+AppIcon v-if f.starred starFill 13）；td3 fmtTime；td4 类型（文件夹/ext.toUpperCase()+' 文件'/文件）；td5 大小右对齐 fmt（目录空）。样式：`.file-list.virtual tbody tr{height:36px}`+`.fn-nm` 单行省略（窗口化）。

## 4. 组内调用关系

```
Explorer.vue ──imports──▶ explorer/{sortEntries,fileNames,paths,fileIcons,exts,tabs,
    │                        selection,virtualWindow,highlight,menus} + FileGrid.vue + FileList.vue
    │                        + stores/{windows,session,appstate,apps,ui,transfer,dialog}
    │                        + api/modules + utils/{drop,shareEncrypt,clipboard,viewTransition,mobile}
    │                        + shell/UploadOptionsDialog.vue + components/AppIcon.vue
    ├──opens──▶ 'shared'（SharedBrowser.vue，L129 store.open）
    └──opens──▶ terminal / settings / picasa / officeeditor / pdfbox 等（store.open）

fileIcons.ts ──imports──▶ exts.ts（ARCHIVE_EXTS）
fileIcons.ts ◀──consumers── Explorer.vue:586 / shell/GlobalSearchPanel.vue:85 /
                              apps/StorageAnalysis.vue:103 / themes/windows/WinSearchWin.vue:84
menus.ts ──imports──▶ stores/ui（MenuItem 类型）、sortEntries（SortMode 类型）；仅被 Explorer 消费
FileGrid.vue / FileList.vue ──imports──▶ api/modules（FileItem 类型）、AppIcon；仅被 Explorer 消费
SharedBrowser.vue ──独立──▶ api/modules(userShareApi) + stores/{dialog,transfer,ui} +
                              shell/UploadOptionsDialog.vue + AppIcon；**不消费 explorer/ 任何模块**
explorer/tabs.ts、selection.ts、highlight.ts、paths.ts、sortEntries.ts、virtualWindow.ts、fileNames.ts、exts.ts：无相互依赖（仅 menus→sortEntries、fileIcons→exts 两条模块内边）
```

## 5. 与后端 API 对应（router.go 已核行号）

| 前端调用 | 后端路由（server/internal/handler/router.go） |
|---|---|
| fsApi.policies → GET /policies | L87 |
| fsApi.list → GET /fs/list | L89 |
| fsApi.mkdir / rename → POST /fs/mkdir、/fs/rename | L90、L91 |
| fsApi.move / copy / cross-copy / cross-move / delete → POST /fs/* | L92–96 |
| 记事本读写 → GET/POST /fs/text | L97–98 |
| fsApi.search → GET /fs/search | L99 |
| fsApi.globalSearch / searchContent(kind=content) → GET /fs/global-search | L100（AppGate global_search） |
| fsApi.properties → GET /fs/properties | L101 |
| fsApi.archive → POST /fs/archive；ArchiveViewer → GET /fs/archive/list、/raw | L116；L124–125（AppGate archive_view） |
| clipApi.clip → POST /clip | L122（AppGate clip） |
| 版本历史 → GET /fileversions、/fileversions/download、POST /fileversions/restore | L128–130（AppGate version） |
| 上传泵 → POST /upload/init、PUT /upload/chunk/:sid/:idx、POST /upload/complete | L133–135（chunk timeout 0、complete timeout 180s 异步合并，modules.ts:473–484） |
| 收藏 → GET/POST/DELETE /stars | L143–145 |
| 去重 → POST /fs/dup-purge | L148 |
| 标签 → GET/POST/PUT/DELETE /tags、/tags/:id/objects、/tags/set、/fs/path-tags | L156–162 |
| 最近 → GET/POST /recent | L165–166 |
| PDF → GET /fs/pdf/info；POST /fs/pdf/merge、/split | L151–153（merge/split AppGate pdf_toolbox） |
| 公开分享 → GET/POST /shares、DELETE /shares/:id、POST /shares/:id/encrypt-file | L185–198（AppGate share） |
| Office 徽章 → GET /office/status、POST /office/status-batch | L206–207（AppGate office）；/s/:token/office/status L58 |
| 离线下载 → POST/GET /offline、DELETE /offline/:id | L217–219（AppGateAny offline_http|bt） |
| 站内共享管理 → POST/GET /usershares、DELETE /usershares/:id、GET /usershares/with-me | L240–243（AppGate usershare；with-me 无门） |
| SharedBrowser → GET /shared/:id/info、/list、/raw、/download | L244–247 |
| SharedBrowser 写 → POST /shared/:id/mkdir、/upload、/upload/init、/delete | L248–252（AppGate usershare） |
| 直链 → POST /fs/dlink | L294 |

**owner_id 语义（usershare.go 已核）**：UploadInit（L516）`owner=userOfID(sh.OwnerID)`（L590）；ownerQuotaPrecheck（L600；注释 L629：共享盘写入配额按落盘目录属主=共享创建者的配额判定，查 id/quota_mb/group_id/used_bytes）；`InitUpload(x.user.ID, sh.OwnerID, sh.PolicyID, full, name, size, chunkSize, hash)`（L603，操作者+属主双 id）；Upload（L447）同款（L480–498）；删除 emitFileEvent `{"sharedBy":sh.OwnerID}`（L710）+addQuota(sh.OwnerID,-released)（L714）。office.go：GET /api/office/config?shareId=&rel=&mode=edit|view（ro 共享强制 view，L362–376）；GET /api/office/status?policyId=&path= 或 ?shareId=&rel=（L517–533）；loadShareByID（L228）供非 :id 路由复用。前端 transfer.ts:208 `addFiles(policyId,parent,files,shareId?,strategy?)` 第 4 参=shareId→init 路由到 /shared/:id/upload/init，分片/完成/状态/取消复用 /upload/*（modules.ts:506–509 注释）。**前端注释与后端语义一致 ✓**。

## 6. 改动痕迹（无 .git，仅注释证据）

- tabs.ts:18–21：「2026-10-27 闪屏反馈」→ items/itemsPath 标签级缓存。
- fileIcons.ts:1–5：「从 Explorer.vue 抽出，便于单测」「注意既有差异，抽取时原样保留」——模块化重构批次。
- virtualWindow.ts 头注释：3000 项 1.2s/90–150ms 实测数据→窗口化改造；「把改动风险关在大目录里」。
- Explorer.vue:1503「图片查看器已下线」→ 默认 Picasa；:1522–1524「此前双击落入下载分支」→ EML 查看器；:1610–1611 officeeditor 字段补齐（修「无法在线预览」报错）；usagePct 注释「修复旧版硬编码 10GB 误红」。
- SharedBrowser.vue:140「大文件不再受单次直传限制」→ 从 userShareApi.upload 单次直传迁移到统一上传泵（userShareApi.upload 单次端点 modules.ts:500–505 仍在，SharedBrowser 内已无调用方；其它调用方未排查）。
- 批次编号注释：B10（标签拖出成窗）、B15（视图切换 withViewTransition）、C4（网页剪藏）、A11（压缩格式级联）——增量改造批次痕迹。
- Explorer.vue:2963 `/* ZTESTMARKERQWX 9f3a */` 遗留测试标记。
- TODO/FIXME/WIP/zcode：web/src/apps 下 grep 0 命中——UploadOptionsDialog 为完整实现且已接线（Explorer L287/L571/L1753–1771；SharedBrowser L41/L51/L130–144），**不是 WIP**。

## 7. 疑点列表（按严重度排序）

| # | 位置 | 疑点 |
|---|---|---|
| S1 | Explorer.vue:2963 | `/* ZTESTMARKERQWX 9f3a */` 遗留测试标记（</style> 后死代码），应清理 |
| S2 | SharedBrowser.vue:66,70 | history 为普通数组→canBack computed 永不更新→**返回按钮恒禁用（实锤 bug）** |
| S3 | SharedBrowser.vue:114–122,108 | iconOf 内联复制未消费 fileIcons.ts（违反唯一事实来源；缺创意文档/cad/exe 映射）；openItem 预览清单缺 ico/mkv/mov |
| S4 | FileList.vue:3 | `:key="f.path"` 无 letter 后缀（FileGrid 为 `f.path+(f.letter||'')`）→跨盘搜索同 path 重复 key 风险 |
| S5 | FileGrid.vue | 网格视图无 starred 收藏标识（FileList 有 starFill）——视图不一致 |
| S6 | menus.ts:180–186 | starItem icon：已收藏→'star'、未收藏→'starFill'，疑似语义反转（spec 未测 icon） |
| S7 | menus.ts:141 vs exts.ts:7 | isExtractable（zip+tar/tgz/tbz2/gz）与 ARCHIVE_EXTS（zip/7z/rar/tar/tgz/tbz2/txz）口径不一致：txz/7z/rar 不可解压、gz 可解压不可浏览；rar=false 有 spec 钉住，txz 缺口无说明 |
| S8 | fileIcons.ts:29 | win12 视频图标名 'fileVidio' 疑拼写错误（缺 e）；若 AppIcon 注册同名则属「错拼成惯例」 |
| S9 | tabs.spec.ts:6–10 | newTab 期望对象缺 contentMode:false——toEqual 下该用例应失败（spec 未同步；静态判断） |
| S10 | Explorer.vue:1841–1847 vs 1853–1859 | 共享盘拖入上传不弹 UploadOptionsDialog（无策略选择），工具栏入口弹——入口不对称 |
| S11 | Explorer.vue:1536 | OFFICE_EXTS 含 'pdf'：pollEditing 需手动剔除、buildOpenWith 中 pdf 同现「Office 编辑器」——依赖约定 |
| S12 | paths.ts:14–16 | sharedPathParse 保留尾斜杠 rel（'/s7/a/'→'a/'），joinPath 不防御——防御性缺口 |
| S13 | SharedBrowser.vue 全局 | 无虚拟化/拖拽上传/快捷键/竞态防护/history 上限——与 Explorer 能力差距（部分或为有意简化） |
| S14 | SharedBrowser.vue:41 | UploadOptionsDialog 未传 :shared（Explorer 传了）——提示文案按非共享显示 |
| S15 | Explorer.vue:1046–1085 | load() catch 静默回落根目录无 toast（loadShared 有）——盘列表失败表现为「空目录」 |
| S16 | highlight.ts:14 | 注释「大小写不敏感（ASCII 范围内）」与实现（全 Unicode toLowerCase）口径不符——注释瑕疵 |

## 8. 结论

apps/explorer 组呈现出清晰的「组件瘦身 + 纯逻辑下沉 + spec 钉行为」重构轨迹：12 个纯逻辑模块全部带完整单测（menus/fileNames/highlight/selection/sortEntries/tabs/virtualWindow/paths/fileIcons 共 9 组 spec），无状态展示组件（FileGrid/FileList）以 props 注入解析器。Explorer.vue 虽仍近 3000 行，但核心算法（窗口化、选择、排序、菜单、路径、历史）均已外移。主要遗留问题集中在：SharedBrowser.vue 的 canBack 响应式 bug（S2）、其游离于 fileIcons 单一事实来源之外（S3）、FileList/FileGrid key 与星标不一致（S4/S5）、以及 tabs.spec 未同步 contentMode（S9）。后端对应关系（尤其共享上传 owner_id=创建者、占其配额）前后端注释互相印证，语义一致。
