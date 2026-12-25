import { promptAction } from '@kit.ArkUI';
import { Api, ApiError } from '../common/Api';
import { CatalogData, CatalogRow, InstalledPkg, Manifest, User, displayName } from '../common/Models';

interface AppDef {
  id: string;
  name: string;
  glyph: string;
  colorA: string;
  colorB: string;
  core: boolean;
  summary: string;
}

interface RecentDef {
  id: string;
  name: string;
  glyph: string;
}

@Component
export struct HomeView {
  @State installed: InstalledPkg[] = [];
  @State catalog: CatalogRow[] = [];
  @State loading: boolean = false;
  @State drawerOpen: boolean = false;
  @State controlOpen: boolean = false;
  @State panel: string = '';
  @State query: string = '';
  @State recent: RecentDef[] = [];
  @State nowText: string = '';
  @State errorText: string = '';
  dark: boolean = true;
  timerId: number = -1;

  onOpenFiles: () => void = () => {};
  onOpenApps: () => void = () => {};
  onOpenPlugin: (id: string, name: string) => void = () => {};
  onLogout: () => void = () => {};

  aboutToAppear(): void {
    this.updateClock();
    this.timerId = setInterval(() => { this.updateClock(); }, 30000);
    this.refreshApps(false);
  }

  aboutToDisappear(): void {
    if (this.timerId >= 0) {
      clearInterval(this.timerId);
    }
  }

  updateClock(): void {
    const d = new Date();
    const hh = d.getHours().toString().padStart(2, '0');
    const mm = d.getMinutes().toString().padStart(2, '0');
    this.nowText = hh + ':' + mm;
  }

  async refreshApps(force: boolean): Promise<void> {
    this.loading = true;
    this.errorText = '';
    try {
      const inst: InstalledPkg[] = await Api.installedPackages();
      this.installed = inst;
      try {
        const cat: CatalogData = await Api.mobileCatalog(force);
        this.catalog = cat.apps ?? [];
      } catch (e) {
        this.catalog = [];
      }
    } catch (e) {
      if (e instanceof ApiError) {
        this.errorText = e.message;
      } else {
        this.errorText = '应用列表加载失败';
      }
    } finally {
      this.loading = false;
    }
  }

  greeting(): string {
    const h = new Date().getHours();
    if (h < 6) {
      return '夜深了';
    }
    if (h < 12) {
      return '早上好';
    }
    if (h < 14) {
      return '中午好';
    }
    if (h < 18) {
      return '下午好';
    }
    return '晚上好';
  }

  dateText(): string {
    const d = new Date();
    const weeks: string[] = ['周日', '周一', '周二', '周三', '周四', '周五', '周六'];
    return (d.getMonth() + 1) + '月' + d.getDate() + '日 ' + weeks[d.getDay()];
  }

  coreApps(): AppDef[] {
    const list: AppDef[] = [
      { id: 'files', name: '文件', glyph: '📁', colorA: '#FFB84D', colorB: '#F08A24', core: true, summary: '云盘文件管理' },
      { id: 'appcenter', name: '应用中心', glyph: '🧩', colorA: '#5B8FFF', colorB: '#3B58E0', core: true, summary: '移动应用插件' },
      { id: 'tasks', name: '传输', glyph: '⇅', colorA: '#36B37E', colorB: '#12805B', core: true, summary: '上传下载与最近使用' },
      { id: 'settings', name: '设置', glyph: '⚙', colorA: '#8E9BB5', colorB: '#56627C', core: true, summary: '账户与连接' }
    ];
    return list;
  }

  pluginApps(): AppDef[] {
    const out: AppDef[] = [];
    for (let i = 0; i < this.installed.length; i++) {
      const p = this.installed[i];
      const m: Manifest = p.manifest ?? { id: p.appId ?? '' };
      const id = p.appId ?? m.id;
      let glyph = displayName(m).substring(0, 1);
      const key = (id + ' ' + displayName(m)).toLowerCase();
      if (key.indexOf('photo') >= 0 || key.indexOf('gallery') >= 0 || key.indexOf('相册') >= 0) {
        glyph = '🖼';
      } else if (key.indexOf('note') >= 0 || key.indexOf('笔记') >= 0) {
        glyph = '📝';
      } else if (key.indexOf('music') >= 0 || key.indexOf('音乐') >= 0) {
        glyph = '🎵';
      } else if (key.indexOf('calc') >= 0 || key.indexOf('计算') >= 0) {
        glyph = '🧮';
      } else if (key.indexOf('pdf') >= 0) {
        glyph = '📄';
      }
      out.push({ id: id, name: displayName(m), glyph: glyph, colorA: '#A875FF', colorB: '#6E44D4', core: false, summary: m.summary ?? '移动插件' });
    }
    return out;
  }

  allApps(): AppDef[] {
    return this.coreApps().concat(this.pluginApps());
  }

  filteredApps(): AppDef[] {
    const q = this.query.trim().toLowerCase();
    if (q.length === 0) {
      return this.allApps();
    }
    const out: AppDef[] = [];
    const src = this.allApps();
    for (let i = 0; i < src.length; i++) {
      const a = src[i];
      if ((a.name + a.id + a.summary).toLowerCase().indexOf(q) >= 0) {
        out.push(a);
      }
    }
    return out;
  }

  launch(app: AppDef): void {
    this.drawerOpen = false;
    this.query = '';
    const exists = this.recent.some((r: RecentDef) => r.id === app.id);
    if (!exists) {
      const r: RecentDef = { id: app.id, name: app.name, glyph: app.glyph };
      this.recent = [r].concat(this.recent.slice(0, 5));
    }
    if (app.id === 'files') {
      this.onOpenFiles();
    } else if (app.id === 'appcenter') {
      this.onOpenApps();
    } else if (app.id === 'tasks') {
      this.panel = 'tasks';
    } else if (app.id === 'settings') {
      this.panel = 'settings';
    } else if (app.id === 'more') {
      this.drawerOpen = true;
    } else {
      this.onOpenPlugin(app.id, app.name);
    }
  }

  galleryApp(): AppDef | null {
    const plugins = this.pluginApps();
    for (let i = 0; i < plugins.length; i++) {
      const k = (plugins[i].id + ' ' + plugins[i].name).toLowerCase();
      if (k.indexOf('photo') >= 0 || k.indexOf('gallery') >= 0 || k.indexOf('album') >= 0 || k.indexOf('相册') >= 0) {
        return plugins[i];
      }
    }
    return null;
  }

  @Builder
  statusBar() {
    Row() {
      Text(this.nowText)
        .fontSize(14)
        .fontWeight(FontWeight.Bold)
        .fontColor('#FFFFFF')
      Blank()
      Text('5G  ▰▰▰  🔋')
        .fontSize(12)
        .fontColor('#FFFFFFCC')
    }
    .width('100%')
    .padding({ left: 22, right: 22, top: 12, bottom: 6 })
  }

  @Builder
  appIcon(app: AppDef, size: number) {
    Column({ space: 6 }) {
      Stack({ alignContent: Alignment.Center }) {
        Text(app.glyph)
          .fontSize(size * 0.44)
          .fontColor('#FFFFFF')
          .fontWeight(FontWeight.Bold)
      }
      .width(size)
      .height(size)
      .borderRadius(size * 0.29)
      .linearGradient({
        angle: 145,
        colors: [[app.colorA, 0.0], [app.colorB, 1.0]]
      })
      .shadow({ radius: 12, color: '#33000000', offsetY: 5 })
      Text(app.name)
        .fontSize(12)
        .fontWeight(FontWeight.Medium)
        .fontColor('#FFFFFF')
        .maxLines(2)
        .textAlign(TextAlign.Center)
        .textOverflow({ overflow: TextOverflow.Ellipsis })
        .lineHeight(15)
    }
    .width('100%')
    .onClick(() => { this.launch(app); })
  }

  @Builder
  dockButton(app: AppDef) {
    Column({ space: 3 }) {
      Text(app.glyph)
        .fontSize(22)
        .fontColor('#FFFFFF')
      Text(app.name)
        .fontSize(10)
        .fontColor('#E6FFFFFF')
        .maxLines(1)
    }
    .layoutWeight(1)
    .onClick(() => { this.launch(app); })
  }

  @Builder
  homePanel() {
    Column() {
      this.statusBar()
      Column({ space: 4 }) {
        Row() {
          Column({ space: 3 }) {
            Text(this.greeting())
              .fontSize(24)
              .fontWeight(FontWeight.Bold)
              .fontColor('#FFFFFF')
            Text((Api.site.siteName ?? 'CloudPan') + ' · ' + (Api.user?.nickname ?? Api.user?.username ?? '用户') + ' · ' + this.dateText())
              .fontSize(12)
              .fontColor('#B8FFFFFF')
              .maxLines(1)
          }
          .layoutWeight(1)
          .alignItems(HorizontalAlign.Start)

          Button((Api.user?.username ?? 'C').substring(0, 1).toUpperCase())
            .width(42)
            .height(42)
            .fontSize(17)
            .fontColor('#FFFFFF')
            .backgroundColor('#33FFFFFF')
            .borderRadius(21)
            .onClick(() => { this.controlOpen = true; })
        }
        .width('100%')

        Row({ space: 8 }) {
          Text('🔍').fontSize(14)
          Text('搜索应用与云文件').fontSize(14).fontColor('#D0FFFFFF')
        }
        .width('100%')
        .height(42)
        .padding({ left: 14, right: 14 })
        .margin({ top: 12, bottom: 14 })
        .borderRadius(21)
        .backgroundColor('#2BFFFFFF')
        .onClick(() => { this.drawerOpen = true; })

        if (this.errorText.length > 0) {
          Text(this.errorText)
            .fontSize(12)
            .fontColor('#FFD0D0')
            .width('100%')
            .padding(8)
            .borderRadius(10)
            .backgroundColor('#33FF5A6E')
            .onClick(() => { this.refreshApps(true); })
        }

        Grid() {
          ForEach(this.allApps(), (app: AppDef) => {
            GridItem() {
              this.appIcon(app, 58)
            }
          }, (app: AppDef) => app.id)
        }
        .columnsTemplate('1fr 1fr 1fr 1fr')
        .rowsGap(18)
        .columnsGap(8)
        .scrollBar(BarState.Off)
        .layoutWeight(1)
        .margin({ top: 6 })
      }
      .width('100%')
      .layoutWeight(1)
      .padding({ left: 18, right: 18 })

      Row() {
        this.dockButton(this.coreApps()[0])
        this.dockButton(this.coreApps()[2])
        if (this.galleryApp() !== null) {
          this.dockButton(this.galleryApp() as AppDef)
        }
        this.dockButton(this.coreApps()[3])
        this.dockButton({ id: 'more', name: '更多', glyph: '⋯', colorA: '#6079C9', colorB: '#33446E', core: false, summary: '全部应用' })
      }
      .width('92%')
      .height(72)
      .padding({ left: 6, right: 6 })
      .margin({ bottom: 12 })
      .borderRadius(28)
      .backgroundColor('#99141C3E')
    }
    .width('100%')
    .height('100%')
  }

  @Builder
  drawerPanel() {
    Column() {
      Blank()
      Column({ space: 12 }) {
        Row() {
          Text('全部应用').fontSize(19).fontWeight(FontWeight.Bold).fontColor('#FFFFFF')
          Blank()
          Text('关闭').fontSize(14).fontColor('#A8B8D8').onClick(() => { this.drawerOpen = false; })
        }
        .width('100%')

        TextInput({ placeholder: '搜索应用', text: this.query })
          .height(44)
          .fontSize(14)
          .fontColor('#FFFFFF')
          .placeholderColor('#FFFFFF88')
          .backgroundColor('#24FFFFFF')
          .borderRadius(22)
          .onChange((v: string) => { this.query = v; })

        Row({ space: 10 }) {
          Button('🧩 打开应用中心')
            .layoutWeight(1)
            .height(42)
            .fontSize(13)
            .fontColor('#FFFFFF')
            .backgroundColor('#2E4A9E')
            .borderRadius(14)
            .onClick(() => { this.drawerOpen = false; this.onOpenApps(); })
          Button(this.loading ? '同步中…' : '↻ 刷新应用')
            .layoutWeight(1)
            .height(42)
            .fontSize(13)
            .fontColor('#FFFFFF')
            .backgroundColor('#33FFFFFF')
            .borderRadius(14)
            .onClick(() => { this.refreshApps(true); })
        }
        .width('100%')

        if (this.query.trim().length === 0 && this.recent.length > 0) {
          Text('最近使用').fontSize(12).fontColor('#99FFFFFF').width('100%')
          Row({ space: 8 }) {
            ForEach(this.recent.slice(0, 4), (r: RecentDef) => {
              Text(r.glyph + ' ' + r.name)
                .fontSize(12)
                .fontColor('#FFFFFF')
                .padding({ left: 12, right: 12, top: 7, bottom: 7 })
                .borderRadius(16)
                .backgroundColor('#26FFFFFF')
                .onClick(() => {
                  const app = this.allApps().find((a: AppDef) => a.id === r.id);
                  if (app !== undefined) {
                    this.launch(app);
                  } else {
                    this.onOpenPlugin(r.id, r.name);
                  }
                })
            }, (r: RecentDef) => r.id)
          }
          .width('100%')
        }

        Text(this.query.trim().length === 0 ? '仅显示已安装且适配手机端的应用插件' : '搜索结果')
          .fontSize(12)
          .fontColor('#99FFFFFF')
          .width('100%')

        Grid() {
          ForEach(this.filteredApps(), (app: AppDef) => {
            GridItem() {
              this.appIcon(app, 56)
            }
          }, (app: AppDef) => app.id)
        }
        .columnsTemplate('1fr 1fr 1fr 1fr')
        .rowsGap(16)
        .columnsGap(6)
        .scrollBar(BarState.Off)
        .layoutWeight(1)
      }
      .width('100%')
      .height('86%')
      .padding({ left: 18, right: 18, top: 12, bottom: 22 })
      .borderRadius({ topLeft: 30, topRight: 30 })
      .backgroundColor('#F2141B38')
      .onClick(() => {})
    }
    .width('100%')
    .height('100%')
    .backgroundColor('#66000000')
    .onClick(() => { this.drawerOpen = false; })
  }

  @Builder
  controlPanel() {
    Column() {
      Blank()
      Column({ space: 12 }) {
        Row({ space: 10 }) {
          Stack({ alignContent: Alignment.Center }) {
            Text((Api.user?.username ?? 'C').substring(0, 1).toUpperCase()).fontSize(20).fontColor('#FFFFFF')
          }
          .width(44).height(44).borderRadius(22).backgroundColor('#3D5BC4')
          Column({ space: 2 }) {
            Text(Api.user?.nickname ?? Api.user?.username ?? '用户').fontSize(16).fontWeight(FontWeight.Bold).fontColor('#FFFFFF')
            Text(Api.baseUrl.replace('https://', '')).fontSize(12).fontColor('#9FB0D4').maxLines(1)
          }.layoutWeight(1).alignItems(HorizontalAlign.Start)
          Text('✕').fontSize(18).fontColor('#FFFFFF').onClick(() => { this.controlOpen = false; })
        }.width('100%')

        Row({ space: 10 }) {
          Button('⚙ 设置').layoutWeight(1).height(48).fontColor('#FFFFFF').backgroundColor('#2BFFFFFF').borderRadius(16)
            .onClick(() => { this.controlOpen = false; this.panel = 'settings'; })
          Button('↻ 刷新').layoutWeight(1).height(48).fontColor('#FFFFFF').backgroundColor('#2BFFFFFF').borderRadius(16)
            .onClick(() => { this.refreshApps(true); promptAction.showToast({ message: '正在刷新应用列表' }); })
        }.width('100%')

        Row({ space: 10 }) {
          Button('🧩 应用中心').layoutWeight(1).height(48).fontColor('#FFFFFF').backgroundColor('#2B4A9E').borderRadius(16)
            .onClick(() => { this.controlOpen = false; this.onOpenApps(); })
          Button('退出登录').layoutWeight(1).height(48).fontColor('#FFD0D0').backgroundColor('#33C13D55').borderRadius(16)
            .onClick(() => { this.controlOpen = false; Api.logout(); this.onLogout(); })
        }.width('100%')
      }
      .width('100%')
      .padding(20)
      .borderRadius({ topLeft: 28, topRight: 28 })
      .backgroundColor('#F21A2445')
      .onClick(() => {})
    }
    .width('100%')
    .height('100%')
    .backgroundColor('#55000000')
    .onClick(() => { this.controlOpen = false; })
  }

  @Builder
  settingsPanel() {
    Column({ space: 14 }) {
      Row() {
        Text('‹ 设置').fontSize(20).fontWeight(FontWeight.Bold).fontColor('#FFFFFF').onClick(() => { this.panel = ''; })
        Blank()
      }.width('100%')
      Column({ space: 12 }) {
        Row() {
          Text('账号').fontSize(14).fontColor('#A9B7D6')
          Blank()
          Text(Api.user?.nickname ?? Api.user?.username ?? '未登录').fontSize(14).fontColor('#FFFFFF')
        }.width('100%')
        Divider().color('#22FFFFFF')
        Row() {
          Text('角色').fontSize(14).fontColor('#A9B7D6')
          Blank()
          Text(Api.user?.role ?? 'user').fontSize(14).fontColor('#FFFFFF')
        }.width('100%')
        Divider().color('#22FFFFFF')
        Row() {
          Text('服务器').fontSize(14).fontColor('#A9B7D6')
          Blank()
          Text(Api.baseUrl.replace('https://', '')).fontSize(13).fontColor('#FFFFFF').maxLines(1)
        }.width('100%')
        Divider().color('#22FFFFFF')
        Row() {
          Text('站点').fontSize(14).fontColor('#A9B7D6')
          Blank()
          Text(Api.site.siteName ?? 'CloudPan').fontSize(14).fontColor('#FFFFFF')
        }.width('100%')
      }
      .width('100%')
      .padding(16)
      .borderRadius(20)
      .backgroundColor('#22FFFFFF')

      Button('刷新应用列表').width('100%').height(48).fontColor('#FFFFFF').backgroundColor('#3157BA').borderRadius(16)
        .onClick(() => { this.refreshApps(true); promptAction.showToast({ message: '应用列表已刷新' }); })
      Button('退出登录').width('100%').height(48).fontColor('#FFD0D0').backgroundColor('#33C13D55').borderRadius(16)
        .onClick(() => { Api.logout(); this.onLogout(); })
      Blank()
      Text('CloudPan HarmonyOS NEXT 1.0.0 · 全原生 ArkTS/ArkUI 客户端\n仅应用中心安装的 HTML 移动插件在隔离 Web 容器中打开')
        .fontSize(12).lineHeight(19).fontColor('#8E9FC4').textAlign(TextAlign.Center).width('100%')
    }
    .width('100%')
    .height('100%')
    .padding({ left: 18, right: 18, top: 54 })
  }

  @Builder
  tasksPanel() {
    Column({ space: 14 }) {
      Row() {
        Text('‹ 传输与最近').fontSize(20).fontWeight(FontWeight.Bold).fontColor('#FFFFFF').onClick(() => { this.panel = ''; })
        Blank()
        Text('打开文件管理').fontSize(13).fontColor('#9BB8FF').onClick(() => { this.panel = ''; this.onOpenFiles(); })
      }.width('100%')

      Column({ space: 8 }) {
        Text('上传下载').fontSize(15).fontWeight(FontWeight.Medium).fontColor('#FFFFFF').width('100%')
        Text('文件页内选择任意文件即可分片上传（8MB/片，断点续传），下载可保存到系统文件位置；传输期间由系统任务与客户端持续完成。')
          .fontSize(13).lineHeight(20).fontColor('#B4C0DC').width('100%')
        Button('去文件页上传 / 下载').width('100%').height(46).fontColor('#FFFFFF').backgroundColor('#3157BA').borderRadius(16)
          .onClick(() => { this.panel = ''; this.onOpenFiles(); })
      }.width('100%').padding(16).borderRadius(20).backgroundColor('#22FFFFFF')

      Text('最近使用').fontSize(13).fontColor('#99FFFFFF').width('100%')
      if (this.recent.length === 0) {
        Text('还没有打开过应用').fontSize(13).fontColor('#8E9FC4').width('100%').padding(18)
      } else {
        ForEach(this.recent, (r: RecentDef) => {
          Row({ space: 10 }) {
            Text(r.glyph).fontSize(22)
            Text(r.name).fontSize(15).fontColor('#FFFFFF').layoutWeight(1)
            Text('打开').fontSize(13).fontColor('#9BB8FF')
          }
          .width('100%').padding(14).borderRadius(16).backgroundColor('#1EFFFFFF')
          .onClick(() => {
            const app = this.allApps().find((a: AppDef) => a.id === r.id);
            this.panel = '';
            if (app !== undefined) { this.launch(app); } else { this.onOpenPlugin(r.id, r.name); }
          })
        }, (r: RecentDef) => r.id)
      }
      Blank()
    }
    .width('100%')
    .height('100%')
    .padding({ left: 18, right: 18, top: 54 })
  }

  build() {
    Stack() {
      Column()
        .width('100%')
        .height('100%')
        .linearGradient({
          angle: 160,
          colors: [['#152C7C', 0.0], ['#3438B3', 0.45], ['#6B3FB8', 1.0]]
        })

      if (this.panel === 'settings') {
        this.settingsPanel()
      } else if (this.panel === 'tasks') {
        this.tasksPanel()
      } else {
        this.homePanel()
      }

      if (this.drawerOpen) {
        this.drawerPanel()
      }
      if (this.controlOpen) {
        this.controlPanel()
      }
    }
    .width('100%')
    .height('100%')
  }
}
