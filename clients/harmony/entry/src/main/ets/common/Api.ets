import { http } from '@kit.NetworkKit';
import { fileIo } from '@kit.CoreFileKit';
import { common } from '@kit.AbilityKit';
import { Store } from './Store';
import {
  CatalogData, CatalogRow, Envelope, FileItem, FsListData, FsTextData, InstalledPkg,
  LoginData, Manifest, PluginSession, Policy, SiteInfo, UploadInitData, User, supportsMobile
} from './Models';

interface RefreshReq { refreshToken: string; }
interface LoginReq { username: string; password: string; }
interface TextWriteReq { policyId: number; path: string; content: string; }
interface MkdirReq { policyId: number; path: string; name: string; }
interface RenameReq { policyId: number; path: string; newName: string; }
interface DeleteReq { policyId: number; paths: string[]; }
interface UploadInitReq { policyId: number; parent: string; name: string; size: number; chunkSize: number; hash: string; strategy: string; }
interface CompleteReq { sessionId: string; }
interface InstallReq { id: string; version: string; }
interface ToggleReq { id: string; enabled: boolean; }
interface EmptyReq {}

export class ApiError extends Error {
  code: number;

  constructor(message: string, code: number = -1) {
    super(message);
    this.code = code;
  }
}

/** CloudPan 核心 API（HarmonyOS NEXT 原生 HTTP，不经过 WebView 壳）。 */
export class Api {
  static baseUrl: string = '';
  static token: string = '';
  static refreshToken: string = '';
  static user: User | null = null;
  static site: SiteInfo = {};
  static lastError: string = '';

  private static ensureContext(): common.UIAbilityContext {
    const ctx = Store.context;
    if (ctx === null) {
      throw new ApiError('应用上下文尚未初始化');
    }
    return ctx;
  }

  static init(ctx: common.UIAbilityContext): void {
    Store.init(ctx);
    Api.baseUrl = Store.get('baseUrl');
    Api.token = Store.get('token');
    Api.refreshToken = Store.get('refreshToken');
    const uj = Store.get('userJson');
    if (uj.length > 0) {
      try {
        Api.user = JSON.parse(uj) as User;
      } catch (e) {
        Api.user = null;
      }
    }
  }

  static isLoggedIn(): boolean {
    return Api.baseUrl.length > 0 && Api.token.length > 0 && Api.user !== null;
  }

  static normalizeBase(raw: string): string {
    let s = raw.trim();
    while (s.endsWith('/')) {
      s = s.substring(0, s.length - 1);
    }
    if (s.length === 0) {
      return '';
    }
    if (!s.startsWith('http://') && !s.startsWith('https://')) {
      s = 'https://' + s;
    }
    return s;
  }

  static persist(): void {
    Store.set('baseUrl', Api.baseUrl);
    Store.set('token', Api.token);
    Store.set('refreshToken', Api.refreshToken);
    Store.set('userJson', Api.user === null ? '' : JSON.stringify(Api.user));
  }

  static logout(): void {
    Api.token = '';
    Api.refreshToken = '';
    Api.user = null;
    Store.remove('token');
    Store.remove('refreshToken');
    Store.remove('userJson');
  }

  private static async send(method: http.RequestMethod, url: string, body: string | ArrayBuffer | null,
    headers: Record<string, string>, expect: http.HttpDataType): Promise<http.HttpResponse> {
    const req = http.createHttp();
    const opts: http.HttpRequestOptions = {
      method: method,
      header: headers,
      expectDataType: expect,
      connectTimeout: 15000,
      readTimeout: 120000,
      usingCache: false
    };
    if (body !== null) {
      opts.extraData = body;
    }
    try {
      return await req.request(url, opts);
    } catch (e) {
      throw new ApiError('无法连接服务器，请检查域名、网络或 HTTPS 证书');
    } finally {
      req.destroy();
    }
  }

  private static async rawText(method: http.RequestMethod, url: string, body: string | null,
    bearer: string, withAuth: boolean): Promise<string> {
    const headers: Record<string, string> = { 'Content-Type': 'application/json; charset=utf-8', 'Accept': 'application/json' };
    if (withAuth && bearer.length > 0) {
      headers['Authorization'] = 'Bearer ' + bearer;
    }
    const resp = await Api.send(method, url, body, headers, http.HttpDataType.STRING);
    const text = typeof resp.result === 'string' ? resp.result : '';
    if (resp.responseCode < 200 || resp.responseCode >= 300) {
      let msg = '';
      try {
        const e = JSON.parse(text) as Envelope;
        msg = e.msg ?? '';
      } catch (err) {
        msg = '';
      }
      if (msg.length === 0) {
        msg = resp.responseCode === 401 ? '登录已失效，请重新登录' : ('服务器返回 HTTP ' + resp.responseCode);
      }
      throw new ApiError(msg, resp.responseCode);
    }
    return text;
  }

  private static async refresh(): Promise<boolean> {
    if (Api.refreshToken.length === 0) {
      return false;
    }
    try {
      const rq: RefreshReq = { refreshToken: Api.refreshToken };
      const body = JSON.stringify(rq);
      const text = await Api.rawText(http.RequestMethod.POST, Api.baseUrl + '/api/auth/refresh', body, '', false);
      const env = JSON.parse(text) as Envelope;
      if (env.code !== 0 || env.data === undefined) {
        return false;
      }
      const data = env.data as LoginData;
      if (data.token === undefined || data.token.length === 0) {
        return false;
      }
      Api.token = data.token;
      if (data.refreshToken !== undefined && data.refreshToken.length > 0) {
        Api.refreshToken = data.refreshToken;
      }
      Api.persist();
      return true;
    } catch (e) {
      return false;
    }
  }

  private static async call(method: http.RequestMethod, path: string, body: string | null, retry: boolean = true): Promise<Object> {
    if (Api.baseUrl.length === 0) {
      throw new ApiError('尚未配置服务器地址');
    }
    let status = 0;
    let text = '';
    try {
      const headers: Record<string, string> = { 'Content-Type': 'application/json; charset=utf-8', 'Accept': 'application/json' };
      if (Api.token.length > 0) {
        headers['Authorization'] = 'Bearer ' + Api.token;
      }
      const resp = await Api.send(method, Api.baseUrl + '/api' + path, body, headers, http.HttpDataType.STRING);
      status = resp.responseCode;
      text = typeof resp.result === 'string' ? resp.result : '';
    } catch (e) {
      if (e instanceof ApiError) {
        throw e;
      }
      throw new ApiError('请求失败');
    }
    if (status === 401 && retry && await Api.refresh()) {
      return await Api.call(method, path, body, false);
    }
    if (status < 200 || status >= 300) {
      let msg = '';
      try {
        const em = JSON.parse(text) as Envelope;
        msg = em.msg ?? '';
      } catch (err) {
        msg = '';
      }
      throw new ApiError(msg.length > 0 ? msg : ('服务器返回 HTTP ' + status), status);
    }
    let env: Envelope;
    try {
      env = JSON.parse(text) as Envelope;
    } catch (e) {
      throw new ApiError('服务器响应格式错误');
    }
    if (env.code === 401 && retry && await Api.refresh()) {
      return await Api.call(method, path, body, false);
    }
    if (env.code !== 0) {
      throw new ApiError(env.msg !== undefined && env.msg.length > 0 ? env.msg : ('请求失败（' + env.code + '）'), env.code);
    }
    if (env.data === undefined) {
      const empty: Record<string, string> = {};
      return empty;
    }
    return env.data;
  }

  private static getData(path: string): Promise<Object> {
    return Api.call(http.RequestMethod.GET, path, null);
  }

  private static postData(path: string, obj: Object): Promise<Object> {
    return Api.call(http.RequestMethod.POST, path, JSON.stringify(obj));
  }

  static async siteInfo(base: string): Promise<SiteInfo> {
    const b = Api.normalizeBase(base);
    const text = await Api.rawText(http.RequestMethod.GET, b + '/api/site/public', null, '', false);
    const env = JSON.parse(text) as Envelope;
    const data = env.data as SiteInfo;
    if (data !== undefined) {
      Api.site = data;
    }
    return Api.site;
  }

  static async login(server: string, username: string, password: string): Promise<User> {
    const base = Api.normalizeBase(server);
    if (base.length === 0) {
      throw new ApiError('请输入服务器域名');
    }
    if (!base.startsWith('https://')) {
      throw new ApiError('为保护账号安全，仅支持 HTTPS 服务器地址');
    }
    Api.baseUrl = base;
    await Api.siteInfo(base);
    const lr: LoginReq = { username: username.trim(), password: password };
    const body = JSON.stringify(lr);
    const text = await Api.rawText(http.RequestMethod.POST, base + '/api/auth/login', body, '', false);
    const env = JSON.parse(text) as Envelope;
    if (env.code !== 0 || env.data === undefined) {
      throw new ApiError(env.msg !== undefined && env.msg.length > 0 ? env.msg : '登录失败', env.code);
    }
    const data = env.data as LoginData;
    Api.token = data.token;
    Api.refreshToken = data.refreshToken;
    Api.user = data.user;
    Api.persist();
    return data.user;
  }

  static async loadMe(): Promise<User> {
    const data = await Api.getData('/auth/me');
    const u = data as User;
    Api.user = u;
    Api.persist();
    return u;
  }

  static async policies(): Promise<Policy[]> {
    const data = await Api.getData('/policies');
    return data as Policy[];
  }

  static async listFiles(policyId: number, path: string): Promise<FileItem[]> {
    const data = await Api.getData('/fs/list?policyId=' + policyId + '&path=' + encodeURIComponent(path)) as FsListData;
    return data.items ?? [];
  }

  static async readText(policyId: number, path: string): Promise<string> {
    const data = await Api.getData('/fs/text?policyId=' + policyId + '&path=' + encodeURIComponent(path)) as FsTextData;
    return data.content ?? '';
  }

  static async writeText(policyId: number, path: string, content: string): Promise<void> {
    const rq: TextWriteReq = { policyId: policyId, path: path, content: content };
    await Api.postData('/fs/text', rq);
  }

  static async mkdir(policyId: number, path: string, name: string): Promise<void> {
    const rq: MkdirReq = { policyId: policyId, path: path, name: name };
    await Api.postData('/fs/mkdir', rq);
  }

  static async rename(policyId: number, path: string, newName: string): Promise<void> {
    const rq: RenameReq = { policyId: policyId, path: path, newName: newName };
    await Api.postData('/fs/rename', rq);
  }

  static async deletePaths(policyId: number, paths: string[]): Promise<void> {
    const rq: DeleteReq = { policyId: policyId, paths: paths };
    await Api.postData('/fs/delete', rq);
  }

  static rawUrl(policyId: number, path: string): string {
    return Api.baseUrl + '/api/fs/raw?policyId=' + policyId + '&path=' + encodeURIComponent(path);
  }

  static downloadUrl(policyId: number, path: string): string {
    return Api.baseUrl + '/api/fs/download?policyId=' + policyId + '&path=' + encodeURIComponent(path);
  }

  /** 带鉴权请求二进制内容，自动处理 401 刷新。 */
  static async requestBytes(url: string): Promise<ArrayBuffer> {
    let resp = await Api.send(http.RequestMethod.GET, url, null, { 'Authorization': 'Bearer ' + Api.token }, http.HttpDataType.ARRAY_BUFFER);
    if (resp.responseCode === 401 && await Api.refresh()) {
      resp = await Api.send(http.RequestMethod.GET, url, null, { 'Authorization': 'Bearer ' + Api.token }, http.HttpDataType.ARRAY_BUFFER);
    }
    if (resp.responseCode < 200 || resp.responseCode >= 300) {
      throw new ApiError('下载失败 HTTP ' + resp.responseCode, resp.responseCode);
    }
    return resp.result as ArrayBuffer;
  }

  static async downloadBytes(policyId: number, path: string): Promise<ArrayBuffer> {
    return await Api.requestBytes(Api.downloadUrl(policyId, path));
  }

  private static async uploadChunk(sid: string, index: number, bytes: ArrayBuffer): Promise<void> {
    const headers: Record<string, string> = {
      'Authorization': 'Bearer ' + Api.token,
      'Content-Type': 'application/octet-stream',
      'Accept': 'application/json'
    };
    const resp = await Api.send(http.RequestMethod.PUT, Api.baseUrl + '/api/upload/chunk/' + sid + '/' + index, bytes, headers, http.HttpDataType.STRING);
    if (resp.responseCode === 401 && await Api.refresh()) {
      headers['Authorization'] = 'Bearer ' + Api.token;
      const retry = await Api.send(http.RequestMethod.PUT, Api.baseUrl + '/api/upload/chunk/' + sid + '/' + index, bytes, headers, http.HttpDataType.STRING);
      if (retry.responseCode < 200 || retry.responseCode >= 300) {
        throw new ApiError('上传分片失败 HTTP ' + retry.responseCode, retry.responseCode);
      }
      return;
    }
    if (resp.responseCode < 200 || resp.responseCode >= 300) {
      throw new ApiError('上传分片失败 HTTP ' + resp.responseCode, resp.responseCode);
    }
    const text = typeof resp.result === 'string' ? resp.result : '';
    if (text.trimStart().startsWith('{')) {
      const env = JSON.parse(text) as Envelope;
      if (env.code !== 0) {
        throw new ApiError(env.msg ?? '上传分片失败', env.code);
      }
    }
  }

  /** 从系统文件 URI 分片上传（8MB/片，可断点续传）。 */
  static async uploadFromUri(uri: string, policyId: number, parent: string, name: string, onProgress: (pct: number) => void): Promise<string> {
    const file = fileIo.openSync(uri, fileIo.OpenMode.READ_ONLY);
    try {
      const stat = fileIo.statSync(file.fd);
      const size = stat.size;
      if (size <= 0) {
        throw new ApiError('文件为空或无法读取');
      }
      const chunkSize = 8 * 1024 * 1024;
      const initRq: UploadInitReq = {
        policyId: policyId, parent: parent, name: name, size: size, chunkSize: chunkSize, hash: '', strategy: 'rename'
      };
      const initObj = await Api.postData('/upload/init', initRq) as UploadInitData;
      if (initObj.instant === true || initObj.skipped === true) {
        onProgress(100);
        return initObj.path ?? (parent + '/' + name);
      }
      const sid = initObj.sessionId ?? '';
      if (sid.length === 0) {
        throw new ApiError('上传初始化失败：缺少 sessionId');
      }
      const total = initObj.totalChunks ?? Math.ceil(size / chunkSize);
      const done: number[] = initObj.received ?? [];
      for (let idx = 0; idx < total; idx++) {
        if (done.indexOf(idx) >= 0) {
          onProgress(Math.floor(((idx + 1) * 100) / total));
          continue;
        }
        const pos = idx * chunkSize;
        const want = Math.min(chunkSize, size - pos);
        const buf = new ArrayBuffer(want);
        fileIo.readSync(file.fd, buf, { offset: pos, length: want });
        await Api.uploadChunk(sid, idx, buf);
        onProgress(Math.floor(((idx + 1) * 100) / total));
      }
      const cr: CompleteReq = { sessionId: sid };
      await Api.postData('/upload/complete', cr);
      return parent + '/' + name;
    } finally {
      fileIo.closeSync(file);
    }
  }

  // ---- 移动应用中心 ----
  static async installedPackages(): Promise<InstalledPkg[]> {
    const data = await Api.getData('/appstore/apps?device=mobile');
    const list = data as InstalledPkg[];
    const out: InstalledPkg[] = [];
    for (let i = 0; i < list.length; i++) {
      const p = list[i];
      if (supportsMobile(p.manifest)) {
        out.push(p);
      }
    }
    return out;
  }

  static async mobileCatalog(refresh: boolean = false): Promise<CatalogData> {
    const data = await Api.getData('/mobile/appstore/catalog' + (refresh ? '?refresh=1' : '')) as CatalogData;
    const apps: CatalogRow[] = [];
    const src = data.apps ?? [];
    for (let i = 0; i < src.length; i++) {
      if (supportsMobile(src[i].entry)) {
        apps.push(src[i]);
      }
    }
    const out: CatalogData = {
      apps: apps,
      canInstall: data.canInstall === true,
      url: data.url ?? ''
    };
    return out;
  }

  static async installApp(id: string, version: string = ''): Promise<InstalledPkg> {
    const ir: InstallReq = { id: id, version: version };
    const data = await Api.postData('/admin/appstore/install', ir);
    return data as InstalledPkg;
  }

  static async toggleApp(id: string, enabled: boolean): Promise<void> {
    const tr: ToggleReq = { id: id, enabled: enabled };
    await Api.postData('/admin/appstore/toggle', tr);
  }

  static async uninstallApp(id: string): Promise<void> {
    await Api.call(http.RequestMethod.DELETE, '/admin/appstore/install/' + encodeURIComponent(id), null);
  }

  static async createSession(appId: string): Promise<PluginSession> {
    const er: EmptyReq = {};
    const data = await Api.postData('/appstore/apps/' + encodeURIComponent(appId) + '/session', er) as PluginSession;
    if (!supportsMobile(data.manifest)) {
      throw new ApiError('此应用仅支持桌面端，手机端不能打开');
    }
    return data;
  }

  static pluginEntryUrl(sid: string, manifest: Manifest | undefined): string {
    const fallback: Manifest = { id: '' };
    const m = manifest ?? fallback;
    let entry = (m.mobileEntry !== undefined && m.mobileEntry.length > 0) ? m.mobileEntry : (m.entry ?? 'index.html');
    if (entry.length === 0) {
      entry = 'index.html';
    }
    while (entry.startsWith('/')) {
      entry = entry.substring(1);
    }
    const parts = entry.split('/');
    const encoded: string[] = [];
    for (let i = 0; i < parts.length; i++) {
      encoded.push(encodeURIComponent(parts[i]));
    }
    return Api.baseUrl + '/api/appstore/content/' + encodeURIComponent(sid) + '/' + encoded.join('/');
  }

  static cacheDir(): string {
    return Api.ensureContext().cacheDir;
  }
}
