import { promptAction } from '@kit.ArkUI';
import { Api, ApiError } from '../common/Api';
import { CatalogRow, InstalledPkg, Manifest, displayName, supportsMobile } from '../common/Models';

interface AppCard {
  id: string;
  name: string;
  summary: string;
  version: string;
  installedVersion: string;
  installed: boolean;
  enabled: boolean;
  updateAvailable: boolean;
  privileged: boolean;
}

@Component
export struct AppsView {
  @State installed: InstalledPkg[] = [];
  @State catalog: CatalogRow[] = [];
  @State canInstall: boolean = false;
  @State loading: boolean = true;
  @State error: string = '';
  @State query: string = '';
  @State busyId: string = '';
  @State notice: string = '';

  onBack: () => void = () => {};
  onOpen: (appId: string, name: string) => void = () => {};

  aboutToAppear(): void {
    this.reload(false);
  }

  async reload(force: boolean): Promise<void> {
    this.loading = true;
    this.error = '';
    try {
      const inst = await Api.installedPackages();
      this.installed = inst;
      try {
        const cat = await Api.mobileCatalog(force);
        this.catalog = cat.apps ?? [];
        this.canInstall = cat.canInstall === true;
      } catch (e) {
        this.error = e instanceof ApiError ? e.message : '应用目录获取失败';
      }
    } catch (e) {
      this.error = e instanceof ApiError ? e.message : '已安装应用加载失败';
    } finally {
      this.loading = false;
    }
  }

  cards(): AppCard[] {
    const out: AppCard[] = [];
    const instMap: Map<string, InstalledPkg> = new Map<string, InstalledPkg>();
    for (let i = 0; i < this.installed.length; i++) {
      const p = this.installed[i];
      const id = p.appId ?? (p.manifest?.id ?? '');
      instMap.set(id, p);
    }
    const seen: string[] = [];
    for (let i = 0; i < this.catalog.length; i++) {
      const row = this.catalog[i];
      const m: Manifest = row.entry ?? { id: '' };
      if (!supportsMobile(row.entry) || m.id.length === 0) {
        continue;
      }
      const ip = instMap.get(m.id);
      const installed = row.installed === true || ip !== undefined;
      const iv = row.installedVersion ?? ip?.version ?? '';
      const enabled = row.enabled !== undefined ? row.enabled : (ip?.enabled ?? false);
      const version = m.version ?? '';
      out.push({
        id: m.id, name: displayName(m), summary: m.summary ?? '', version: version,
        installedVersion: iv, installed: installed, enabled: enabled,
        updateAvailable: row.updateAvailable === true || (installed && version.length > 0 && iv.length > 0 && version !== iv && version.localeCompare(iv) > 0),
        privileged: m.privileged === true
      });
      seen.push(m.id);
    }
    for (let i = 0; i < this.installed.length; i++) {
      const p = this.installed[i];
      const m: Manifest = p.manifest ?? { id: p.appId ?? '' };
      const id = p.appId ?? m.id;
      if (id.length === 0 || seen.indexOf(id) >= 0) {
        continue;
      }
      out.push({
        id: id, name: displayName(m), summary: m.summary ?? '', version: m.version ?? '',
        installedVersion: p.version ?? '', installed: true, enabled: p.enabled !== false,
        updateAvailable: false, privileged: m.privileged === true
      });
    }
    const q = this.query.trim().toLowerCase();
    if (q.length === 0) {
      return out;
    }
    return out.filter((c: AppCard) => (c.name + c.id + c.summary).toLowerCase().indexOf(q) >= 0);
  }

  async doInstall(id: string, version: string, label: string): Promise<void> {
    if (this.busyId.length > 0) {
      return;
    }
    if (!this.canInstall) {
      promptAction.showToast({ message: '当前账号不是管理员，无法安装应用' });
      return;
    }
    this.busyId = id;
    this.notice = '';
    try {
      await Api.installApp(id, version);
      this.notice = label;
      promptAction.showToast({ message: label });
      await this.reload(false);
    } catch (e) {
      const msg = e instanceof ApiError ? e.message : '安装失败';
      this.error = msg;
      promptAction.showToast({ message: msg });
    } finally {
      this.busyId = '';
    }
  }

  async doToggle(id: string, enabled: boolean): Promise<void> {
    if (this.busyId.length > 0) {
      return;
    }
    if (!this.canInstall) {
      promptAction.showToast({ message: '当前账号不是管理员，无法启停应用' });
      return;
    }
    this.busyId = id;
    try {
      await Api.toggleApp(id, !enabled);
      this.notice = !enabled ? '已启用应用' : '已停用应用';
      await this.reload(false);
    } catch (e) {
      this.error = e instanceof ApiError ? e.message : '操作失败';
    } finally {
      this.busyId = '';
    }
  }

  async doUninstall(id: string): Promise<void> {
    if (this.busyId.length > 0) {
      return;
    }
    if (!this.canInstall) {
      promptAction.showToast({ message: '当前账号不是管理员，无法卸载应用' });
      return;
    }
    this.busyId = id;
    try {
      await Api.uninstallApp(id);
      this.notice = '已卸载应用';
      await this.reload(false);
    } catch (e) {
      this.error = e instanceof ApiError ? e.message : '卸载失败';
    } finally {
      this.busyId = '';
    }
  }

  @Builder
  cardView(c: AppCard) {
    Column({ space: 10 }) {
      Row({ space: 11 }) {
        Stack({ alignContent: Alignment.Center }) {
          Text('🧩').fontSize(24)
        }
        .width(48).height(48).borderRadius(15).backgroundColor('#4B76E8')

        Column({ space: 3 }) {
          Text(c.name).fontSize(17).fontWeight(FontWeight.Bold).fontColor('#FFFFFF').maxLines(1)
          Text((c.installedVersion.length > 0 ? ('v' + c.installedVersion) : ('v' + (c.version.length > 0 ? c.version : '?'))) + (c.summary.length > 0 ? (' · ' + c.summary) : ''))
            .fontSize(12).fontColor('#A9B7D6').maxLines(2).textOverflow({ overflow: TextOverflow.Ellipsis })
        }
        .layoutWeight(1)
        .alignItems(HorizontalAlign.Start)

        Text(!c.installed ? '未安装' : (c.enabled ? '已安装' : '已停用'))
          .fontSize(11)
          .fontColor(c.installed ? '#8CE3BC' : '#B6C2DC')
          .padding({ left: 9, right: 9, top: 5, bottom: 5 })
          .borderRadius(12)
          .backgroundColor(c.installed ? '#2934B37E' : '#22FFFFFF')
      }
      .width('100%')

      if (c.summary.length > 0 && c.installedVersion.length > 0) {
        Text(c.summary).fontSize(12).lineHeight(18).fontColor('#A9B7D6').width('100%')
      }

      Row({ space: 6 }) {
        if (c.updateAvailable) {
          Text('新版本 v' + c.version).fontSize(10).fontColor('#9CC2FF').padding({ left: 7, right: 7, top: 3, bottom: 3 }).borderRadius(7).backgroundColor('#334B8EFF')
        }
        if (c.privileged) {
          Text('高权限插件').fontSize(10).fontColor('#D0B4FF').padding({ left: 7, right: 7, top: 3, bottom: 3 }).borderRadius(7).backgroundColor('#338A55E0')
        }
        Text('适配手机').fontSize(10).fontColor('#8CE3BC').padding({ left: 7, right: 7, top: 3, bottom: 3 }).borderRadius(7).backgroundColor('#2934B37E')
      }
      .width('100%')

      Row({ space: 8 }) {
        if (!c.installed) {
          Button(this.busyId === c.id ? '正在安装…' : '安装到云手机')
            .layoutWeight(1).height(40).fontSize(13).fontColor('#FFFFFF').backgroundColor('#3157BA').borderRadius(12)
            .enabled(this.canInstall && this.busyId.length === 0)
            .onClick(() => { this.doInstall(c.id, c.version, '已安装「' + c.name + '」'); })
        } else {
          Button('打开').layoutWeight(1).height(40).fontSize(13).fontColor('#FFFFFF').backgroundColor('#3157BA').borderRadius(12)
            .onClick(() => { this.onOpen(c.id, c.name); })
          if (c.updateAvailable) {
            Button('更新').height(40).fontSize(12).fontColor('#FFFFFF').backgroundColor('#3E579C').borderRadius(12)
              .enabled(this.canInstall && this.busyId.length === 0)
              .onClick(() => { this.doInstall(c.id, c.version, '已更新「' + c.name + '」'); })
          }
          Button(c.enabled ? '停用' : '启用').height(40).fontSize(12).fontColor('#FFFFFF').backgroundColor('#2B3E77').borderRadius(12)
            .enabled(this.canInstall && this.busyId.length === 0)
            .onClick(() => { this.doToggle(c.id, c.enabled); })
          Button('卸载').height(40).fontSize(12).fontColor('#FFD0D0').backgroundColor('#33C13D55').borderRadius(12)
            .enabled(this.canInstall && this.busyId.length === 0)
            .onClick(() => { this.doUninstall(c.id); })
        }
      }
      .width('100%')
    }
    .width('100%')
    .padding(14)
    .borderRadius(20)
    .backgroundColor('#22FFFFFF')
  }

  build() {
    Stack() {
      Column()
        .width('100%')
        .height('100%')
        .linearGradient({ angle: 170, colors: [['#101A3D', 0.0], ['#1B2757', 1.0]] })

      Column({ space: 10 }) {
        Row({ space: 6 }) {
          Text('‹').fontSize(32).fontColor('#FFFFFF').width(42).height(42).textAlign(TextAlign.Center)
            .onClick(() => { this.onBack(); })
          Column({ space: 2 }) {
            Text('云应用中心').fontSize(20).fontWeight(FontWeight.Bold).fontColor('#FFFFFF')
            Text('只展示声明支持 mobile 的应用插件 · ' + this.cards().length + ' 个').fontSize(12).fontColor('#A9B7D6')
          }.layoutWeight(1).alignItems(HorizontalAlign.Start)
          Text('↻').fontSize(22).fontColor('#FFFFFF').width(40).height(40).textAlign(TextAlign.Center)
            .onClick(() => { this.reload(true); })
        }
        .width('100%')

        TextInput({ placeholder: '搜索移动应用', text: this.query })
          .height(42).fontSize(14).fontColor('#FFFFFF').placeholderColor('#FFFFFF88')
          .backgroundColor('#22FFFFFF').borderRadius(20)
          .onChange((v: string) => { this.query = v; })

        if (!this.canInstall) {
          Text('当前账号不是管理员：可浏览移动应用并打开已安装插件；安装、更新、卸载需管理员操作。')
            .fontSize(12).lineHeight(18).fontColor('#FFD49B').width('100%')
            .padding(10).borderRadius(12).backgroundColor('#33FF9F43')
        }
        if (this.error.length > 0) {
          Text(this.error).fontSize(12).fontColor('#FFD0D0').width('100%')
        }
        if (this.notice.length > 0) {
          Text(this.notice).fontSize(12).fontColor('#9CE7C2').width('100%')
        }

        if (this.loading && this.cards().length === 0) {
          Column({ space: 10 }) {
            LoadingProgress().width(38).height(38).color('#8FB1FF')
            Text('正在读取移动应用目录…').fontSize(13).fontColor('#9FB0D4')
          }.width('100%').layoutWeight(1).justifyContent(FlexAlign.Center)
        } else if (this.cards().length === 0) {
          Column({ space: 8 }) {
            Text('🧩').fontSize(40)
            Text('暂未上架移动端插件').fontSize(16).fontWeight(FontWeight.Medium).fontColor('#FFFFFF')
            Text('管理员在插件 manifest 声明 devices 包含 mobile 后，这里会自动显示并支持安装到云手机。')
              .fontSize(12).lineHeight(19).fontColor('#9FB0D4').textAlign(TextAlign.Center)
          }.width('100%').layoutWeight(1).justifyContent(FlexAlign.Center).padding(24)
        } else {
          List({ space: 10 }) {
            ForEach(this.cards(), (c: AppCard) => {
              ListItem() {
                this.cardView(c)
              }
            }, (c: AppCard) => c.id)
          }
          .width('100%')
          .layoutWeight(1)
          .scrollBar(BarState.Off)
        }
      }
      .width('100%')
      .height('100%')
      .padding({ left: 14, right: 14, top: 44 })
    }
    .width('100%')
    .height('100%')
  }
}
