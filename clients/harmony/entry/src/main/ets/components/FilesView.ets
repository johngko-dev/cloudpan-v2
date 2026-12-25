import { common } from '@kit.AbilityKit';
import { fileIo, picker } from '@kit.CoreFileKit';
import { promptAction } from '@kit.ArkUI';
import { Api, ApiError } from '../common/Api';
import { FileItem, Policy } from '../common/Models';

@Component
export struct FilesView {
  @State policies: Policy[] = [];
  @State policyId: number = 0;
  @State policyName: string = '文件';
  @State path: string = '/';
  @State items: FileItem[] = [];
  @State loading: boolean = false;
  @State error: string = '';
  @State query: string = '';
  @State uploading: boolean = false;
  @State uploadName: string = '';
  @State uploadProgress: number = 0;
  @State dialog: string = '';
  @State dialogInput: string = '';
  @State actionItem: FileItem | null = null;
  @State downloadingName: string = '';
  downloading: boolean = false;

  onBack: () => void = () => {};
  onOpen: (policyId: number, path: string, name: string) => void = () => {};

  aboutToAppear(): void {
    this.initPolicies();
  }

  async initPolicies(): Promise<void> {
    this.loading = true;
    this.error = '';
    try {
      const list = await Api.policies();
      this.policies = list;
      let chosen: Policy | null = null;
      for (let i = 0; i < list.length; i++) {
        if (list[i].type === 'local') {
          chosen = list[i];
          break;
        }
      }
      if (chosen === null && list.length > 0) {
        chosen = list[0];
      }
      if (chosen !== null) {
        this.policyId = chosen.id;
        this.policyName = chosen.name;
        await this.loadList();
      }
    } catch (e) {
      this.error = e instanceof ApiError ? e.message : '无法加载存储位置';
    } finally {
      this.loading = false;
    }
  }

  async loadList(): Promise<void> {
    if (this.policyId === 0) {
      return;
    }
    this.loading = true;
    this.error = '';
    try {
      this.items = await Api.listFiles(this.policyId, this.path);
    } catch (e) {
      this.error = e instanceof ApiError ? e.message : '目录加载失败';
    } finally {
      this.loading = false;
    }
  }

  visibleItems(): FileItem[] {
    const q = this.query.trim().toLowerCase();
    const src = this.items;
    const out: FileItem[] = [];
    for (let i = 0; i < src.length; i++) {
      if (q.length === 0 || src[i].name.toLowerCase().indexOf(q) >= 0) {
        out.push(src[i]);
      }
    }
    out.sort((a: FileItem, b: FileItem) => {
      if (a.isDir !== b.isDir) {
        return a.isDir ? -1 : 1;
      }
      return a.name.localeCompare(b.name);
    });
    return out;
  }

  glyph(f: FileItem): string {
    if (f.isDir) {
      return '📁';
    }
    const ext = (f.ext !== undefined && f.ext.length > 0 ? f.ext : f.name.substring(f.name.lastIndexOf('.') + 1)).toLowerCase();
    if (['jpg', 'jpeg', 'png', 'webp', 'gif', 'bmp', 'heic'].indexOf(ext) >= 0) {
      return '🖼';
    }
    if (['mp4', 'mkv', 'webm', 'mov', 'avi'].indexOf(ext) >= 0) {
      return '🎬';
    }
    if (['mp3', 'flac', 'wav', 'aac', 'ogg', 'm4a'].indexOf(ext) >= 0) {
      return '🎵';
    }
    if (ext === 'pdf') {
      return '📕';
    }
    if (['txt', 'md', 'log', 'json', 'xml', 'yml', 'yaml', 'js', 'ts', 'go', 'kt', 'py', 'html', 'css', 'sh'].indexOf(ext) >= 0) {
      return '📄';
    }
    if (['doc', 'docx', 'xls', 'xlsx', 'ppt', 'pptx'].indexOf(ext) >= 0) {
      return '📊';
    }
    return '📦';
  }

  formatBytes(n: number): string {
    if (n < 1024) {
      return n + ' B';
    }
    if (n < 1024 * 1024) {
      return (n / 1024).toFixed(1) + ' KB';
    }
    if (n < 1024 * 1024 * 1024) {
      return (n / 1024 / 1024).toFixed(1) + ' MB';
    }
    return (n / 1024 / 1024 / 1024).toFixed(2) + ' GB';
  }

  isUploadable(): boolean {
    for (let i = 0; i < this.policies.length; i++) {
      if (this.policies[i].id === this.policyId) {
        return this.policies[i].uploadCapable !== false;
      }
    }
    return true;
  }

  async pickAndUpload(): Promise<void> {
    if (this.uploading || this.policyId === 0) {
      return;
    }
    if (!this.isUploadable()) {
      promptAction.showToast({ message: '当前存储位置不支持上传' });
      return;
    }
    try {
      const ctx = getContext(this) as common.UIAbilityContext;
      const p = new picker.DocumentViewPicker(ctx);
      const opt = new picker.DocumentSelectOptions();
      opt.maxSelectNumber = 6;
      const uris: string[] = await p.select(opt);
      if (uris.length === 0) {
        return;
      }
      this.uploading = true;
      for (let i = 0; i < uris.length; i++) {
        const raw = uris[i];
        let name = raw.substring(raw.lastIndexOf('/') + 1);
        try {
          name = decodeURIComponent(name);
        } catch (e) {
          // 保留原始名称
        }
        const idx = name.indexOf('?');
        if (idx >= 0) {
          name = name.substring(0, idx);
        }
        if (name.length === 0) {
          name = 'upload-' + Date.now();
        }
        this.uploadName = name;
        this.uploadProgress = 0;
        const parent = this.path;
        await Api.uploadFromUri(raw, this.policyId, parent, name, (pct: number) => {
          this.uploadProgress = pct;
        });
      }
      promptAction.showToast({ message: '上传完成' });
      await this.loadList();
    } catch (e) {
      promptAction.showToast({ message: e instanceof ApiError ? ('上传失败：' + e.message) : '上传已取消或失败' });
    } finally {
      this.uploading = false;
      this.uploadName = '';
    }
  }

  async downloadItem(item: FileItem): Promise<void> {
    if (this.downloading) {
      return;
    }
    this.downloading = true;
    this.downloadingName = item.name;
    try {
      const ctx = getContext(this) as common.UIAbilityContext;
      const p = new picker.DocumentViewPicker(ctx);
      const opt = new picker.DocumentSaveOptions();
      opt.newFileNames = [item.name];
      const uris: string[] = await p.save(opt);
      if (uris.length === 0) {
        return;
      }
      const bytes = await Api.downloadBytes(this.policyId, item.path);
      const file = fileIo.openSync(uris[0], fileIo.OpenMode.READ_WRITE | fileIo.OpenMode.TRUNC);
      fileIo.writeSync(file.fd, bytes);
      fileIo.closeSync(file);
      promptAction.showToast({ message: '已保存：' + item.name });
    } catch (e) {
      promptAction.showToast({ message: e instanceof ApiError ? ('下载失败：' + e.message) : '下载已取消或失败' });
    } finally {
      this.downloading = false;
      this.downloadingName = '';
    }
  }

  async confirmDialog(): Promise<void> {
    const p = this.policyId;
    const val = this.dialogInput.trim();
    const mode = this.dialog;
    if (mode === 'mkdir') {
      if (val.length === 0) {
        return;
      }
      this.dialog = '';
      try {
        await Api.mkdir(p, this.path, val);
        await this.loadList();
      } catch (e) {
        promptAction.showToast({ message: e instanceof ApiError ? e.message : '新建文件夹失败' });
      }
    } else if (mode === 'rename' && this.actionItem !== null) {
      if (val.length === 0) {
        return;
      }
      const target = this.actionItem;
      this.dialog = '';
      this.actionItem = null;
      try {
        await Api.rename(p, target.path, val);
        await this.loadList();
      } catch (e) {
        promptAction.showToast({ message: e instanceof ApiError ? e.message : '重命名失败' });
      }
    }
  }

  async deleteItem(item: FileItem): Promise<void> {
    this.dialog = '';
    this.actionItem = null;
    try {
      const paths: string[] = [item.path];
      await Api.deletePaths(this.policyId, paths);
      promptAction.showToast({ message: '已删除 ' + item.name });
      await this.loadList();
    } catch (e) {
      promptAction.showToast({ message: e instanceof ApiError ? e.message : '删除失败' });
    }
  }

  goUp(): void {
    if (this.path === '/') {
      return;
    }
    const i = this.path.lastIndexOf('/');
    this.path = i <= 0 ? '/' : this.path.substring(0, i);
    this.loadList();
  }

  openPolicy(p: Policy): void {
    this.policyId = p.id;
    this.policyName = p.name;
    this.path = '/';
    this.query = '';
    this.loadList();
  }

  @Builder
  header() {
    Column({ space: 8 }) {
      Row({ space: 6 }) {
        Text('‹')
          .fontSize(32)
          .fontColor('#FFFFFF')
          .width(42)
          .height(42)
          .textAlign(TextAlign.Center)
          .onClick(() => { this.onBack(); })
        Column({ space: 2 }) {
          Text(this.policyName)
            .fontSize(19)
            .fontWeight(FontWeight.Bold)
            .fontColor('#FFFFFF')
          Text(this.path === '/' ? '根目录' : this.path)
            .fontSize(12)
            .fontColor('#A9B7D6')
            .maxLines(1)
            .textOverflow({ overflow: TextOverflow.Ellipsis })
        }
        .layoutWeight(1)
        .alignItems(HorizontalAlign.Start)

        Text('↻')
          .fontSize(22)
          .fontColor('#FFFFFF')
          .width(40)
          .height(40)
          .textAlign(TextAlign.Center)
          .onClick(() => { this.loadList(); })
      }
      .width('100%')

      if (this.policies.length > 1) {
        Scroll() {
          Row({ space: 8 }) {
            ForEach(this.policies, (p: Policy) => {
              Text(p.letter + ': ' + p.name)
                .fontSize(12)
                .fontColor(this.policyId === p.id ? '#16245B' : '#FFFFFF')
                .padding({ left: 12, right: 12, top: 6, bottom: 6 })
                .borderRadius(16)
                .backgroundColor(this.policyId === p.id ? '#FFFFFF' : '#2BFFFFFF')
                .onClick(() => { this.openPolicy(p); })
            }, (p: Policy) => p.id.toString())
          }
        }
        .scrollable(ScrollDirection.Horizontal)
        .scrollBar(BarState.Off)
        .width('100%')
      }

      TextInput({ placeholder: '在当前文件夹搜索', text: this.query })
        .height(42)
        .fontSize(14)
        .fontColor('#FFFFFF')
        .placeholderColor('#FFFFFF88')
        .backgroundColor('#22FFFFFF')
        .borderRadius(20)
        .onChange((v: string) => { this.query = v; })
    }
    .width('100%')
    .padding({ left: 12, right: 12, top: 44, bottom: 8 })
  }

  @Builder
  listArea() {
    Column() {
      if (this.path !== '/') {
        Row({ space: 10 }) {
          Text('↩').fontSize(18).fontColor('#9BB8FF')
          Text('返回上级目录').fontSize(14).fontColor('#FFFFFF')
        }
        .width('100%')
        .padding({ left: 14, right: 14, top: 11, bottom: 11 })
        .onClick(() => { this.goUp(); })
      }

      if (this.error.length > 0) {
        Row({ space: 8 }) {
          Text(this.error).fontSize(12).fontColor('#FFD0D0').layoutWeight(1)
          Text('重试').fontSize(13).fontColor('#9BB8FF').onClick(() => { this.loadList(); })
        }
        .width('100%')
        .padding(10)
        .margin({ bottom: 4 })
        .borderRadius(12)
        .backgroundColor('#33FF5A6E')
      }

      if (this.loading && this.items.length === 0) {
        Column({ space: 10 }) {
          LoadingProgress().width(38).height(38).color('#8FB1FF')
          Text('正在加载目录…').fontSize(13).fontColor('#9FB0D4')
        }
        .width('100%')
        .layoutWeight(1)
        .justifyContent(FlexAlign.Center)
      } else if (this.visibleItems().length === 0) {
        Column({ space: 8 }) {
          Text('📂').fontSize(42)
          Text(this.query.length > 0 ? '没有匹配的文件' : '这个文件夹还是空的').fontSize(14).fontColor('#A9B7D6')
          if (this.query.length === 0 && this.isUploadable()) {
            Text('点击下方「上传」选择文件').fontSize(12).fontColor('#7E90B8')
          }
        }
        .width('100%')
        .layoutWeight(1)
        .justifyContent(FlexAlign.Center)
      } else {
        List({ space: 4 }) {
          ForEach(this.visibleItems(), (f: FileItem) => {
            ListItem() {
              Row({ space: 10 }) {
                Text(this.glyph(f))
                  .width(44)
                  .height(44)
                  .fontSize(22)
                  .textAlign(TextAlign.Center)
                  .borderRadius(13)
                  .backgroundColor('#1FFFFFFF')
                Column({ space: 3 }) {
                  Text(f.name)
                    .fontSize(15)
                    .fontWeight(FontWeight.Medium)
                    .fontColor('#FFFFFF')
                    .maxLines(1)
                    .textOverflow({ overflow: TextOverflow.Ellipsis })
                  Text(f.isDir ? '文件夹' : this.formatBytes(f.size))
                    .fontSize(12)
                    .fontColor('#8E9FC4')
                }
                .layoutWeight(1)
                .alignItems(HorizontalAlign.Start)

                Text('⋯')
                  .fontSize(22)
                  .fontColor('#B8C6E0')
                  .width(38)
                  .height(38)
                  .textAlign(TextAlign.Center)
                  .onClick(() => {
                    this.actionItem = f;
                    this.dialog = 'actions';
                  })
              }
              .width('100%')
              .padding({ left: 8, right: 8, top: 8, bottom: 8 })
              .borderRadius(16)
              .onClick(() => {
                if (f.isDir) {
                  this.path = f.path;
                  this.loadList();
                } else {
                  this.onOpen(this.policyId, f.path, f.name);
                }
              })
            }
          }, (f: FileItem) => f.path)
        }
        .width('100%')
        .layoutWeight(1)
        .scrollBar(BarState.Off)
        .padding({ left: 6, right: 6 })
      }

      if (this.uploading) {
        Column({ space: 6 }) {
          Row() {
            Text('⬆ ' + this.uploadName).fontSize(12).fontColor('#FFFFFF').layoutWeight(1).maxLines(1)
            Text(this.uploadProgress + '%').fontSize(12).fontColor('#9BB8FF')
          }.width('100%')
          Progress({ value: this.uploadProgress, total: 100, type: ProgressType.Linear })
            .width('100%').height(4).color('#7FA8FF').backgroundColor('#33FFFFFF')
        }
        .width('100%')
        .padding({ left: 12, right: 12, top: 8, bottom: 8 })
      }

      Row({ space: 6 }) {
        Button('⬆ 上传').layoutWeight(1).height(46).fontSize(14).fontColor('#FFFFFF').backgroundColor('#3157BA').borderRadius(15)
          .enabled(!this.uploading && this.policyId !== 0)
          .onClick(() => { this.pickAndUpload(); })
        Button('＋ 新建文件夹').layoutWeight(1).height(46).fontSize(13).fontColor('#FFFFFF').backgroundColor('#2B3E77').borderRadius(15)
          .enabled(this.policyId !== 0)
          .onClick(() => {
            this.dialogInput = '';
            this.dialog = 'mkdir';
          })
        Button('刷新').height(46).fontSize(13).fontColor('#FFFFFF').backgroundColor('#2B3E77').borderRadius(15)
          .onClick(() => { this.loadList(); })
      }
      .width('100%')
      .padding({ left: 10, right: 10, top: 8, bottom: 14 })
    }
    .width('100%')
    .layoutWeight(1)
  }

  @Builder
  dialogOverlay() {
    Column() {
      Column({ space: 14 }) {
        if (this.dialog === 'mkdir') {
          Text('新建文件夹').fontSize(18).fontWeight(FontWeight.Bold).fontColor('#FFFFFF').width('100%')
          TextInput({ placeholder: '文件夹名称', text: this.dialogInput })
            .height(46).fontColor('#FFFFFF').placeholderColor('#FFFFFF88').backgroundColor('#22FFFFFF').borderRadius(14)
            .onChange((v: string) => { this.dialogInput = v; })
          Row({ space: 10 }) {
            Button('取消').layoutWeight(1).height(44).fontColor('#FFFFFF').backgroundColor('#2BFFFFFF').borderRadius(14)
              .onClick(() => { this.dialog = ''; })
            Button('创建').layoutWeight(1).height(44).fontColor('#16245B').backgroundColor('#FFFFFF').borderRadius(14)
              .onClick(() => { this.confirmDialog(); })
          }.width('100%')
        } else if (this.dialog === 'rename' && this.actionItem !== null) {
          Text('重命名 · ' + this.actionItem.name).fontSize(17).fontWeight(FontWeight.Bold).fontColor('#FFFFFF').width('100%').maxLines(1)
          TextInput({ placeholder: '新名称', text: this.dialogInput })
            .height(46).fontColor('#FFFFFF').placeholderColor('#FFFFFF88').backgroundColor('#22FFFFFF').borderRadius(14)
            .onChange((v: string) => { this.dialogInput = v; })
          Row({ space: 10 }) {
            Button('取消').layoutWeight(1).height(44).fontColor('#FFFFFF').backgroundColor('#2BFFFFFF').borderRadius(14)
              .onClick(() => { this.dialog = ''; this.actionItem = null; })
            Button('保存').layoutWeight(1).height(44).fontColor('#16245B').backgroundColor('#FFFFFF').borderRadius(14)
              .onClick(() => { this.confirmDialog(); })
          }.width('100%')
        } else if (this.dialog === 'actions' && this.actionItem !== null) {
          Text(this.actionItem.name).fontSize(17).fontWeight(FontWeight.Bold).fontColor('#FFFFFF').width('100%').maxLines(2)
          if (!this.actionItem.isDir) {
            Button('⬇ 下载 / 保存到本地').width('100%').height(46).fontColor('#FFFFFF').backgroundColor('#3157BA').borderRadius(14)
              .onClick(() => {
                const target = this.actionItem as FileItem;
                this.dialog = '';
                this.actionItem = null;
                this.downloadItem(target);
              })
          }
          if (!this.actionItem.isDir) {
            Button('👁 在线打开').width('100%').height(46).fontColor('#FFFFFF').backgroundColor('#2B3E77').borderRadius(14)
              .onClick(() => {
                const target = this.actionItem as FileItem;
                this.dialog = '';
                this.actionItem = null;
                this.onOpen(this.policyId, target.path, target.name);
              })
          }
          Button('✎ 重命名').width('100%').height(46).fontColor('#FFFFFF').backgroundColor('#2B3E77').borderRadius(14)
            .onClick(() => {
              this.dialogInput = this.actionItem?.name ?? '';
              this.dialog = 'rename';
            })
          Button('🗑 删除').width('100%').height(46).fontColor('#FFD0D0').backgroundColor('#33C13D55').borderRadius(14)
            .onClick(() => {
              if (this.actionItem !== null) {
                this.deleteItem(this.actionItem as FileItem);
              }
            })
          Button('取消').width('100%').height(42).fontColor('#FFFFFF').backgroundColor('#2BFFFFFF').borderRadius(14)
            .onClick(() => { this.dialog = ''; this.actionItem = null; })
        }
      }
      .width('86%')
      .constraintSize({ maxWidth: 420 })
      .padding(20)
      .borderRadius(24)
      .backgroundColor('#F21A2445')
      .onClick(() => {})
    }
    .width('100%')
    .height('100%')
    .justifyContent(FlexAlign.Center)
    .backgroundColor('#77000000')
    .onClick(() => { this.dialog = ''; })
  }

  build() {
    Stack() {
      Column()
        .width('100%')
        .height('100%')
        .linearGradient({ angle: 170, colors: [['#101A3D', 0.0], ['#1B2757', 1.0]] })

      Column() {
        this.header()
        this.listArea()
      }
      .width('100%')
      .height('100%')

      if (this.dialog.length > 0) {
        this.dialogOverlay()
      }
    }
    .width('100%')
    .height('100%')
  }
}
