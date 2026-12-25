import { Api } from '../common/Api';
import { HomeView } from '../components/HomeView';
import { FilesView } from '../components/FilesView';
import { AppsView } from '../components/AppsView';
import { PreviewView } from '../components/PreviewView';
import { PluginView } from '../components/PluginView';
import { SetupView } from '../components/SetupView';

@Entry
@Component
struct Index {
  @State loggedIn: boolean = false;
  @State view: string = 'home';
  @State previewPolicyId: number = 0;
  @State previewPath: string = '/';
  @State previewName: string = '';
  @State pluginId: string = '';
  @State pluginName: string = '应用';

  aboutToAppear(): void {
    this.loggedIn = Api.isLoggedIn();
  }

  onBackPress(): boolean {
    if (this.view === 'preview') {
      this.view = 'files';
      return true;
    }
    if (this.view === 'plugin') {
      this.view = 'home';
      return true;
    }
    if (this.view === 'files' || this.view === 'apps') {
      this.view = 'home';
      return true;
    }
    return false;
  }

  build() {
    Stack() {
      if (!this.loggedIn) {
        SetupView({
          onLoggedIn: () => {
            this.loggedIn = true;
            this.view = 'home';
          }
        })
      } else if (this.view === 'files') {
        FilesView({
          onBack: () => { this.view = 'home'; },
          onOpen: (policyId: number, path: string, name: string) => {
            this.previewPolicyId = policyId;
            this.previewPath = path;
            this.previewName = name;
            this.view = 'preview';
          }
        })
      } else if (this.view === 'preview') {
        PreviewView({
          policyId: this.previewPolicyId,
          path: this.previewPath,
          name: this.previewName,
          onBack: () => { this.view = 'files'; }
        })
      } else if (this.view === 'apps') {
        AppsView({
          onBack: () => { this.view = 'home'; },
          onOpen: (id: string, name: string) => {
            this.pluginId = id;
            this.pluginName = name;
            this.view = 'plugin';
          }
        })
      } else if (this.view === 'plugin') {
        PluginView({
          appId: this.pluginId,
          appName: this.pluginName,
          onBack: () => { this.view = 'home'; }
        })
      } else {
        HomeView({
          onOpenFiles: () => { this.view = 'files'; },
          onOpenApps: () => { this.view = 'apps'; },
          onOpenPlugin: (id: string, name: string) => {
            this.pluginId = id;
            this.pluginName = name;
            this.view = 'plugin';
          },
          onLogout: () => {
            Api.logout();
            this.loggedIn = false;
            this.view = 'home';
          }
        })
      }
    }
    .width('100%')
    .height('100%')
    .backgroundColor('#0A1026')
  }
}
