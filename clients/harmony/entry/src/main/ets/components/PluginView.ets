import { webview } from '@kit.ArkWeb';
import { promptAction } from '@kit.ArkUI';
import { Api, ApiError } from '../common/Api';
import { PluginSession } from '../common/Models';

/**
 * 仅承载应用中心在线安装的 HTML 移动插件（HarmonyOS NEXT 禁止动态下载原生模块）。
 * 主桌面、文件、应用中心、预览等均为原生 ArkUI 实现。
 */
@Component
export struct PluginView {
  @Prop appId: string = '';
  @Prop appName: string = '应用';
  @State url: string = '';
  @State loading: boolean = true;
  @State error: string = '';
  controller: webview.WebviewController = new webview.WebviewController();
  session: PluginSession | null = null;

  onBack: () => void = () => {};

  aboutToAppear(): void {
    this.start();
  }

  async start(): Promise<void> {
    this.loading = true;
    this.error = '';
    try {
      const s = await Api.createSession(this.appId);
      this.session = s;
      this.url = Api.pluginEntryUrl(s.sid ?? '', s.manifest);
    } catch (e) {
      this.error = e instanceof ApiError ? e.message : '无法加载插件';
      promptAction.showToast({ message: this.error });
    } finally {
      this.loading = false;
    }
  }

  injectBridge(): void {
    const user = Api.user;
    const info = JSON.stringify({
      serverUrl: Api.baseUrl,
      token: Api.token,
      platform: 'harmony',
      appId: this.appId,
      appName: this.appName,
      version: this.session?.version ?? '',
      user: {
        id: user?.id ?? 0,
        username: user?.username ?? '',
        nickname: user?.nickname ?? user?.username ?? '',
        role: user?.role ?? ''
      }
    });
    const js = 'window.CloudPanHarmony = ' + info + ';' +
      'window.CloudPanHost = window.CloudPanHarmony;' +
      'window.CloudPanHost.downloadUrl = function(policyId, path){ return window.CloudPanHarmony.serverUrl + "/api/fs/download?policyId=" + policyId + "&path=" + encodeURIComponent(path); };' +
      'window.CloudPanHost.rawUrl = function(policyId, path){ return window.CloudPanHarmony.serverUrl + "/api/fs/raw?policyId=" + policyId + "&path=" + encodeURIComponent(path); };' +
      'window.dispatchEvent(new CustomEvent("cloudpan-ready", { detail: window.CloudPanHarmony }));';
    try {
      this.controller.runJavaScript(js);
    } catch (e) {
      // 忽略注入失败
    }
  }

  build() {
    Column() {
      Row({ space: 4 }) {
        Text('‹').fontSize(32).fontColor('#FFFFFF').width(44).height(46).textAlign(TextAlign.Center)
          .onClick(() => { this.onBack(); })
        Column({ space: 2 }) {
          Text(this.appName).fontSize(16).fontWeight(FontWeight.Bold).fontColor('#FFFFFF').maxLines(1).textOverflow({ overflow: TextOverflow.Ellipsis })
          Text('移动应用插件 · 隔离 Web 容器').fontSize(11).fontColor('#8FA2C8')
        }
        .layoutWeight(1)
        .alignItems(HorizontalAlign.Start)
        Text('↻').fontSize(22).fontColor('#FFFFFF').width(42).height(46).textAlign(TextAlign.Center)
          .onClick(() => {
            if (this.url.length > 0) {
              this.controller.refresh();
            } else {
              this.start();
            }
          })
      }
      .width('100%')
      .padding({ top: 38 })
      .backgroundColor('#111A2C')

      if (this.error.length > 0) {
        Column({ space: 12 }) {
          Text('插件加载失败').fontSize(17).fontWeight(FontWeight.Bold).fontColor('#FFFFFF')
          Text(this.error).fontSize(13).fontColor('#FFD0D0').textAlign(TextAlign.Center).padding({ left: 28, right: 28 })
          Button('重试').height(42).fontColor('#FFFFFF').backgroundColor('#3157BA').borderRadius(14)
            .onClick(() => { this.start(); })
        }
        .width('100%')
        .layoutWeight(1)
        .justifyContent(FlexAlign.Center)
        .backgroundColor('#0B1220')
      } else if (this.url.length === 0) {
        Column({ space: 10 }) {
          LoadingProgress().width(38).height(38).color('#8FB1FF')
          Text('正在创建安全会话…').fontSize(13).fontColor('#9FB0D4')
        }
        .width('100%')
        .layoutWeight(1)
        .justifyContent(FlexAlign.Center)
        .backgroundColor('#0B1220')
      } else {
        Stack() {
          Web({ src: this.url, controller: this.controller })
            .width('100%')
            .height('100%')
            .backgroundColor('#0B1220')
            .javaScriptAccess(true)
            .domStorageAccess(true)
            .fileAccess(false)
            .onPageEnd(() => {
              this.loading = false;
              this.injectBridge();
            })
          if (this.loading) {
            Progress({ value: 55, total: 100, type: ProgressType.Linear })
              .width('100%')
              .height(3)
              .color('#7FA8FF')
          }
        }
        .width('100%')
        .layoutWeight(1)
      }
    }
    .width('100%')
    .height('100%')
    .backgroundColor('#0B1220')
  }
}
