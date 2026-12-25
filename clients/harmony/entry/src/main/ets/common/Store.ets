import { preferences } from '@kit.ArkData';
import { common } from '@kit.AbilityKit';

/** 本地持久化：服务器地址、登录态、令牌与用户信息（应用沙箱 Preferences）。 */
export class Store {
  private static pref: preferences.Preferences | null = null;
  static context: common.UIAbilityContext | null = null;

  static init(ctx: common.UIAbilityContext): void {
    Store.context = ctx;
    if (Store.pref === null) {
      Store.pref = preferences.getPreferencesSync(ctx, { name: 'cloudpan_session' });
    }
  }

  static get(key: string): string {
    if (Store.pref === null) {
      return '';
    }
    try {
      const v = Store.pref.getSync(key, '');
      return typeof v === 'string' ? v : '';
    } catch (e) {
      return '';
    }
  }

  static set(key: string, value: string): void {
    if (Store.pref === null) {
      return;
    }
    try {
      Store.pref.putSync(key, value);
      Store.pref.flush();
    } catch (e) {
      // 忽略持久化异常，内存会话仍可用
    }
  }

  static remove(key: string): void {
    if (Store.pref === null) {
      return;
    }
    try {
      Store.pref.deleteSync(key);
      Store.pref.flush();
    } catch (e) {
      // ignore
    }
  }
}
