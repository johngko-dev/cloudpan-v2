export interface User {
  id: number;
  username: string;
  nickname?: string;
  role: string;
}

export interface SiteInfo {
  siteName?: string;
  brandLogo?: string;
  guestLogin?: boolean;
  announcement?: string;
}

export interface Policy {
  id: number;
  name: string;
  letter: string;
  type: string;
  usageBytes?: number;
  quotaBytes?: number;
  totalBytes?: number;
  uploadCapable?: boolean;
}

export interface FileItem {
  name: string;
  isDir: boolean;
  size: number;
  modTime: number;
  ext?: string;
  path: string;
}

export interface Manifest {
  id: string;
  name?: string;
  summary?: string;
  version?: string;
  runtime?: string;
  entry?: string;
  mobileEntry?: string;
  devices?: string[];
  privileged?: boolean;
}

export interface InstalledPkg {
  appId?: string;
  version?: string;
  enabled?: boolean;
  manifest?: Manifest;
}

export interface CatalogRow {
  entry?: Manifest;
  installed?: boolean;
  installedVersion?: string;
  enabled?: boolean;
  updateAvailable?: boolean;
}

export interface CatalogData {
  apps?: CatalogRow[];
  canInstall?: boolean;
  url?: string;
}

export interface PluginSession {
  sid?: string;
  version?: string;
  expiresAt?: string;
  manifest?: Manifest;
}

export interface Envelope {
  code: number;
  msg?: string;
  data?: Object;
}

export interface LoginData {
  token: string;
  refreshToken: string;
  user: User;
}

export interface FsListData {
  policy?: Policy;
  path?: string;
  items?: FileItem[];
}

export interface FsTextData {
  content?: string;
}

export interface UploadInitData {
  sessionId?: string;
  totalChunks?: number;
  received?: number[];
  instant?: boolean;
  skipped?: boolean;
  path?: string;
}

export function displayName(m: Manifest | undefined): string {
  if (m === undefined) {
    return '应用';
  }
  const n = m.name ?? '';
  return n.length > 0 ? n : m.id;
}

export function supportsMobile(m: Manifest | undefined): boolean {
  if (m === undefined || m.devices === undefined) {
    return false;
  }
  return m.devices.indexOf('mobile') >= 0;
}
