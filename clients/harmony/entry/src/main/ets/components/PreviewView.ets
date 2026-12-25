import { common } from '@kit.AbilityKit';
import { fileIo, fileUri, picker } from '@kit.CoreFileKit';
import { image } from '@kit.ImageKit';
import { promptAction } from '@kit.ArkUI';
import { Api, ApiError } from '../common/Api';
import { Store } from '../common/Store';

@Component
export struct PreviewView {
  @Prop policyId: number = 0;
  @Prop path: string = '/';
  @Prop name: string = '';
  @State kind: string = 'other';
  @State loading: boolean = true;
  @State error: string = '';
  @State content: string = '';
  @State original: string = '';
  @State editing: boolean = false;
  @State pixel: image.PixelMap | null = null;
  @State mediaUri: string = '';
  @State notice: string = '';
  @State saving: boolean = false;
  cachePath: string = '';

  onBack: () => void = () => {};

  aboutToAppear(): void {
    this.detectKind();
    this.load();
  }

  ext(): string {
    const i = this.name.lastIndexOf('.');
    return i >= 0 ? this.name.substring(i + 1).toLowerCase() : '';
  }

  detectKind(): void {
    const e = this.ext();
    if (['jpg', 'jpeg', 'png', 'webp', 'gif', 'bmp', 'heic', 'heif', 'avif'].indexOf(e) >= 0) {
      this.kind = 'image';
    } else if (['mp4', 'webm', 'mkv', 'mov', 'm4v', '3gp', 'ts'].indexOf(e) >= 0) {
      this.kind = 'video';
    } else if (['mp3', 'flac', 'wav', 'aac', 'ogg', 'm4a', 'opus'].indexOf(e) >= 0) {
      this.kind = 'audio';
    } else if (e === 'pdf') {
      this.kind = 'pdf';
    } else if (['txt', 'md', 'markdown', 'log', 'json', 'xml', 'yml', 'yaml', 'ini', 'conf', 'csv', 'tsv', 'kt', 'java', 'go', 'ts', 'js', 'css', 'html', 'vue', 'py', 'sh', 'bat', 'ps1', 'sql', 'c', 'cpp', 'h', 'rs', 'toml', 'srt', 'vtt', 'properties', 'gradle'].indexOf(e) >= 0) {
      this.kind = 'text';
    } else if (['doc', 'docx', 'xls', 'xlsx', 'ppt', 'pptx'].indexOf(e) >= 0) {
      this.kind = 'office';
    } else {
      this.kind = 'other';
    }
  }

  async load(): Promise<void> {
    this.loading = true;
    this.error = '';
    try {
      if (this.kind === 'image') {
        const bytes = await Api.requestBytes(Api.rawUrl(this.policyId, this.path));
        const src = image.createImageSource(bytes);
        const pm = await src.createPixelMap();
        src.release();
        this.pixel = pm;
      } else if (this.kind === 'text') {
        const text = await Api.readText(this.policyId, this.path);
        this.content = text;
        this.original = text;
      } else if (this.kind === 'video' || this.kind === 'audio') {
        const bytes = await Api.downloadBytes(this.policyId, this.path);
        const p = this.writeCache(bytes);
        this.mediaUri = 'file://' + p;
      }
    } catch (e) {
      this.error = e instanceof ApiError ? e.message : '在线打开失败';
    } finally {
      this.loading = false;
    }
  }

  writeCache(bytes: ArrayBuffer): string {
    const dir = Api.cacheDir();
    const e = this.ext();
    const p = dir + '/cp_preview_' + Date.now() + (e.length > 0 ? ('.' + e) : '');
    const f = fileIo.openSync(p, fileIo.OpenMode.READ_WRITE | fileIo.OpenMode.CREATE | fileIo.OpenMode.TRUNC);
    fileIo.writeSync(f.fd, bytes);
    fileIo.closeSync(f);
    this.cachePath = p;
    return p;
  }

  mimeOf(): string {
    if (this.kind === 'pdf') {
      return 'application/pdf';
    }
    if (this.kind === 'office') {
      const e = this.ext();
      if (e === 'doc' || e === 'docx') {
        return 'application/msword';
      }
      if (e === 'xls' || e === 'xlsx') {
        return 'application/vnd.ms-excel';
      }
      return 'application/vnd.ms-powerpoint';
    }
    return 'application/octet-stream';
  }

  async openWithSystem(): Promise<void> {
    try {
      if (this.cachePath.length === 0) {
        const bytes = await Api.downloadBytes(this.policyId, this.path);
        this.writeCache(bytes);
      }
      const ctx = Store.context;
      if (ctx === null) {
        throw new ApiError('上下文不可用');
      }
      const uri = fileUri.getUriFromPath(this.cachePath);
      await ctx.startAbility({
        action: 'ohos.want.action.viewData',
        uri: uri,
        type: this.mimeOf(),
        flags: 1
      });
    } catch (e) {
      promptAction.showToast({ message: '没有找到可打开此类型文件的应用，可保存到本地后使用 WPS 等应用打开' });
    }
  }

  async saveToLocal(): Promise<void> {
    if (this.saving) {
      return;
    }
    this.saving = true;
    try {
      const ctx = getContext(this) as common.UIAbilityContext;
      const p = new picker.DocumentViewPicker(ctx);
      const opt = new picker.DocumentSaveOptions();
      opt.newFileNames = [this.name];
      const uris: string[] = await p.save(opt);
      if (uris.length === 0) {
        return;
      }
      const bytes = await Api.downloadBytes(this.policyId, this.path);
      const f = fileIo.openSync(uris[0], fileIo.OpenMode.READ_WRITE | fileIo.OpenMode.TRUNC);
      fileIo.writeSync(f.fd, bytes);
      fileIo.closeSync(f);
      promptAction.showToast({ message: '已保存到本地：' + this.name });
    } catch (e) {
      promptAction.showToast({ message: e instanceof ApiError ? ('保存失败：' + e.message) : '已取消保存' });
    } finally {
      this.saving = false;
    }
  }

  async saveText(): Promise<void> {
    if (this.saving) {
      return;
    }
    this.saving = true;
    try {
      await Api.writeText(this.policyId, this.path, this.content);
      this.original = this.content;
      this.editing = false;
      this.notice = '已保存到云端';
      promptAction.showToast({ message: '已保存到云端' });
    } catch (e) {
      const msg = e instanceof ApiError ? e.message : '保存失败';
      this.error = msg;
      promptAction.showToast({ message: msg });
    } finally {
      this.saving = false;
    }
  }

  kindTitle(): string {
    if (this.kind === 'image') {
      return '图片';
    }
    if (this.kind === 'video') {
      return '视频';
    }
    if (this.kind === 'audio') {
      return '音频';
    }
    if (this.kind === 'pdf') {
      return 'PDF 文档';
    }
    if (this.kind === 'text') {
      return '文本';
    }
    if (this.kind === 'office') {
      return 'Office 文档';
    }
    return '文件';
  }

  @Builder
  topBar() {
    Row({ space: 4 }) {
      Text('‹').fontSize(32).fontColor('#FFFFFF').width(42).height(42).textAlign(TextAlign.Center)
        .onClick(() => { this.onBack(); })
      Column({ space: 2 }) {
        Text(this.name).fontSize(16).fontWeight(FontWeight.Bold).fontColor('#FFFFFF').maxLines(1).textOverflow({ overflow: TextOverflow.Ellipsis })
        Text(this.kindTitle() + (this.kind === 'text' ? ' · 可在线编辑' : '')).fontSize(12).fontColor('#9FB0D4')
      }
      .layoutWeight(1)
      .alignItems(HorizontalAlign.Start)

      if (this.kind === 'text') {
        Text(this.editing ? '完成' : '编辑').fontSize(13).fontColor('#9BB8FF').padding(8)
          .onClick(() => { this.editing = !this.editing; })
      }
      if (this.kind === 'image' || this.kind === 'video' || this.kind === 'audio') {
        Text('↻').fontSize(20).fontColor('#FFFFFF').width(36).height(40).textAlign(TextAlign.Center)
          .onClick(() => {
            this.pixel = null;
            this.mediaUri = '';
            this.load();
          })
      }
      Text('⬇').fontSize(20).fontColor('#FFFFFF').width(38).height(40).textAlign(TextAlign.Center)
        .onClick(() => { this.saveToLocal(); })
    }
    .width('100%')
    .padding({ left: 6, right: 6, top: 42, bottom: 6 })
  }

  @Builder
  contentArea() {
    Column() {
      if (this.loading) {
        Column({ space: 10 }) {
          LoadingProgress().width(38).height(38).color('#8FB1FF')
          Text('正在加载内容…').fontSize(13).fontColor('#9FB0D4')
        }.width('100%').layoutWeight(1).justifyContent(FlexAlign.Center)
      } else if (this.error.length > 0) {
        Column({ space: 12 }) {
          Text('⚠️').fontSize(36)
          Text(this.error).fontSize(14).fontColor('#FFD0D0').textAlign(TextAlign.Center).padding({ left: 24, right: 24 })
          Button('重试').height(42).fontColor('#FFFFFF').backgroundColor('#3157BA').borderRadius(14)
            .onClick(() => { this.load(); })
        }.width('100%').layoutWeight(1).justifyContent(FlexAlign.Center)
      } else if (this.kind === 'image' && this.pixel !== null) {
        Scroll() {
          Image(this.pixel)
            .width('100%')
            .objectFit(ImageFit.Contain)
            .borderRadius(10)
        }
        .layoutWeight(1)
        .width('100%')
        .scrollBar(BarState.Off)
        .padding({ left: 6, right: 6, bottom: 14 })
      } else if ((this.kind === 'video' || this.kind === 'audio') && this.mediaUri.length > 0) {
        Column({ space: 12 }) {
          if (this.kind === 'audio') {
            Text('🎵').fontSize(64)
            Text(this.name).fontSize(17).fontWeight(FontWeight.Bold).fontColor('#FFFFFF').textAlign(TextAlign.Center)
          }
          Video({ src: this.mediaUri })
            .width('100%')
            .height(this.kind === 'audio' ? 86 : 300)
            .controls(true)
            .autoPlay(true)
            .loop(false)
            .objectFit(ImageFit.Contain)
          Text('已缓存到应用沙箱，可直接在线播放').fontSize(12).fontColor('#8E9FC4')
        }
        .width('100%')
        .layoutWeight(1)
        .justifyContent(FlexAlign.Center)
        .padding({ left: 12, right: 12 })
      } else if (this.kind === 'text') {
        Column({ space: 8 }) {
          if (this.editing) {
            Row({ space: 10 }) {
              Button(this.saving ? '保存中…' : '保存到云端').layoutWeight(1).height(42).fontSize(13).fontColor('#FFFFFF').backgroundColor('#3157BA').borderRadius(14)
                .enabled(!this.saving)
                .onClick(() => { this.saveText(); })
              Button('取消').layoutWeight(1).height(42).fontSize(13).fontColor('#FFFFFF').backgroundColor('#2B3E77').borderRadius(14)
                .onClick(() => { this.content = this.original; this.editing = false; })
            }.width('100%').padding({ left: 10, right: 10 })
          }
          if (this.notice.length > 0) {
            Text(this.notice).fontSize(12).fontColor('#8CE3BC').width('100%').padding({ left: 14, right: 14 })
          }
          TextArea({ text: this.content, placeholder: '空文件' })
            .width('100%')
            .layoutWeight(1)
            .fontSize(14)
            .fontColor('#EAF0FF')
            .backgroundColor('#16FFFFFF')
            .borderRadius(14)
            .margin({ left: 10, right: 10, bottom: 10 })
            .editable(this.editing)
            .onChange((v: string) => {
              if (this.editing) {
                this.content = v;
              }
            })
        }
        .width('100%')
        .layoutWeight(1)
      } else {
        Column({ space: 12 }) {
          Text(this.kind === 'pdf' ? '📕' : (this.kind === 'office' ? '📊' : '📦')).fontSize(58)
          Text(this.name).fontSize(17).fontWeight(FontWeight.Bold).fontColor('#FFFFFF').textAlign(TextAlign.Center)
          Text(this.kind === 'pdf' || this.kind === 'office'
            ? '该文档会先下载到应用沙箱，再交给系统文档查看器或 WPS 等已安装应用打开，不会上传给第三方。'
            : '此文件类型暂无内置预览，可保存到手机后用第三方应用打开。')
            .fontSize(13).lineHeight(20).fontColor('#A9B7D6').textAlign(TextAlign.Center).padding({ left: 26, right: 26 })
          Button('用本机应用打开').height(46).fontSize(14).fontColor('#FFFFFF').backgroundColor('#3157BA').borderRadius(15)
            .onClick(() => { this.openWithSystem(); })
          Button('保存到本地').height(46).fontSize(14).fontColor('#FFFFFF').backgroundColor('#2B3E77').borderRadius(15)
            .onClick(() => { this.saveToLocal(); })
        }
        .width('100%')
        .layoutWeight(1)
        .justifyContent(FlexAlign.Center)
      }
    }
    .width('100%')
    .layoutWeight(1)
  }

  build() {
    Column() {
      this.topBar()
      this.contentArea()
    }
    .width('100%')
    .height('100%')
    .backgroundColor(this.kind === 'image' || this.kind === 'video' || this.kind === 'audio' ? '#0C111C' : '#101A3D')
  }
}
