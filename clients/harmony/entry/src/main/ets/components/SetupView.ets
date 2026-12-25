import { Api, ApiError } from '../common/Api';
import { SiteInfo, User } from '../common/Models';

@Component
export struct SetupView {
  @State server: string = 'https://yun.johngko.com';
  @State username: string = '';
  @State password: string = '';
  @State busy: boolean = false;
  @State error: string = '';
  @State siteName: string = '';
  onLoggedIn: (u: User) => void = () => {};

  async doLogin(): Promise<void> {
    if (this.busy) {
      return;
    }
    if (this.username.trim().length === 0 || this.password.length === 0) {
      this.error = '请输入账号和密码';
      return;
    }
    this.busy = true;
    this.error = '';
    try {
      const u = await Api.login(this.server, this.username, this.password);
      this.onLoggedIn(u);
    } catch (e) {
      if (e instanceof ApiError) {
        this.error = e.message;
      } else {
        this.error = '登录失败，请检查网络或账号密码';
      }
    } finally {
      this.busy = false;
    }
  }

  async probeSite(): Promise<void> {
    try {
      const s: SiteInfo = await Api.siteInfo(this.server);
      this.siteName = s.siteName ?? 'CloudPan';
      this.error = '';
    } catch (e) {
      this.error = '无法连接该服务器：请检查域名、HTTPS 与网络';
    }
  }

  build() {
    Stack({ alignContent: Alignment.Center }) {
      Column()
        .width('100%')
        .height('100%')
        .linearGradient({
          angle: 165,
          colors: [['#1B3699', 0.0], ['#3F45C4', 0.45], ['#6C3DB7', 1.0]]
        })
      Column({ space: 18 }) {
        Column({ space: 6 }) {
          Text('☁')
            .fontSize(56)
            .fontColor('#FFFFFF')
          Text('CloudPan')
            .fontSize(30)
            .fontWeight(FontWeight.Bold)
            .fontColor('#FFFFFF')
          Text('云手机 · HarmonyOS NEXT 原生客户端')
            .fontSize(13)
            .fontColor('#FFFFFFCC')
        }
        .margin({ bottom: 14 })

        Column({ space: 12 }) {
          Text('连接你的 CloudPan 私有云')
            .fontSize(18)
            .fontWeight(FontWeight.Medium)
            .fontColor('#FFFFFF')
            .width('100%')

          TextInput({ placeholder: '服务器地址，如 https://yun.johngko.com', text: this.server })
            .height(50)
            .fontSize(15)
            .fontColor('#FFFFFF')
            .placeholderColor('#FFFFFF88')
            .backgroundColor('#33FFFFFF')
            .borderRadius(16)
            .onChange((v: string) => { this.server = v; })
            .onBlur(() => { this.probeSite(); })

          TextInput({ placeholder: '账号', text: this.username })
            .height(50)
            .fontSize(15)
            .fontColor('#FFFFFF')
            .placeholderColor('#FFFFFF88')
            .backgroundColor('#33FFFFFF')
            .borderRadius(16)
            .onChange((v: string) => { this.username = v; })

          TextInput({ placeholder: '密码', text: this.password })
            .height(50)
            .fontSize(15)
            .fontColor('#FFFFFF')
            .placeholderColor('#FFFFFF88')
            .backgroundColor('#33FFFFFF')
            .borderRadius(16)
            .type(InputType.Password)
            .onChange((v: string) => { this.password = v; })

          if (this.siteName.length > 0) {
            Text('已发现站点：' + this.siteName)
              .fontSize(12)
              .fontColor('#B6F3D3')
              .width('100%')
          }
          if (this.error.length > 0) {
            Text(this.error)
              .fontSize(13)
              .fontColor('#FFB4C0')
              .width('100%')
          }

          Button(this.busy ? '正在登录…' : '进入云手机')
            .width('100%')
            .height(52)
            .fontSize(17)
            .fontWeight(FontWeight.Medium)
            .fontColor('#23306B')
            .backgroundColor('#FFFFFF')
            .borderRadius(18)
            .enabled(!this.busy)
            .onClick(() => { this.doLogin(); })
        }
        .width('100%')
        .padding(22)
        .borderRadius(28)
        .backgroundColor('#22FFFFFF')

        Text('首次输入并保存后，以后打开就像直接进入另一部手机；文件、应用和桌面状态都来自你的私有云。')
          .fontSize(12)
          .lineHeight(19)
          .fontColor('#FFFFFFAA')
          .textAlign(TextAlign.Center)
      }
      .width('88%')
      .constraintSize({ maxWidth: 460 })
    }
    .width('100%')
    .height('100%')
  }
}
