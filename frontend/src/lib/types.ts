export type Role = "admin" | "operator" | "viewer";

export interface User {
  id: string;
  username: string;
  displayName: string;
  role: Role;
  disabled: boolean;
  createdAt: string;
  updatedAt: string;
  lastLoginAt?: string;
}

export interface AuthStatus {
  setupRequired: boolean;
  authenticated: boolean;
  product: string;
  version: string;
  user?: User;
  csrfToken?: string;
  expiresAt?: string;
}

export interface LoginResponse {
  user: User;
  csrfToken: string;
  expiresAt: string;
}

export interface CPUInfo {
  model: string;
  cores: number;
  usagePercent: number;
  loadOne: number;
  loadFive: number;
  loadFifteen: number;
}

export interface MemoryStats {
  total: number;
  free: number;
  available: number;
  buffers: number;
  cached: number;
  swapTotal: number;
  swapFree: number;
  swapUsed: number;
  used: number;
  usedPercent: number;
}

export interface DiskUsage {
  path: string;
  totalBytes: number;
  usedBytes: number;
  freeBytes: number;
  usedPercent: number;
}

export interface NetworkRate {
  rxBytesPerSec: number;
  txBytesPerSec: number;
  totalRxBytes: number;
  totalTxBytes: number;
}

export interface NetInterfaceRate {
  name: string;
  rxBytes: number;
  txBytes: number;
  rxBytesPerSec: number;
  txBytesPerSec: number;
  errors: number;
  dropped: number;
}

export interface Temperature {
  name: string;
  label: string;
  celsius: number;
  chip?: string;
}

export interface MetricsSnapshot {
  timestamp: string;
  hostname: string;
  os: string;
  kernel: string;
  architecture: string;
  uptimeSeconds: number;
  cpu: CPUInfo;
  memory: MemoryStats;
  disk: DiskUsage[];
  network: NetworkRate;
  interfaces: Record<string, NetInterfaceRate>;
  temperatures: Temperature[];
  processCount: number;
  runningProcesses: number;
}

export interface SystemInfo {
  product: string;
  version: string;
  edition: string;
  os: string;
  osId: string;
  kernel: string;
  architecture: string;
  hostname: string;
  cpuModel: string;
  cpuCores: number;
  memoryTotalBytes: number;
  uptimeSeconds: number;
  bootTime: string;
  timezone: string;
  rebootRequired: boolean;
  dockerVersion?: string;
  helperAvailable: boolean;
  startedAt?: string;
}

export interface HealthCheck {
  id: string;
  label: string;
  status: "ok" | "info" | "warn" | "error" | "unknown";
  detail?: string;
}

export interface ProcessInfo {
  pid: number;
  ppid: number;
  name: string;
  command?: string;
  state: string;
  cpuPercent: number;
  memoryMB: number;
  startedAt?: string;
  user?: string;
}

export interface ContainerInfo {
  id: string;
  name: string;
  image: string;
  state: string;
  status: string;
  createdAt: string;
  ports?: string;
  project?: string;
  service?: string;
  managed: boolean;
}

export interface ContainerStats {
  id: string;
  name: string;
  cpuPercent: number;
  memUsage: string;
  memPercent: number;
  netIo: string;
  blockIo: string;
  pids: number;
}

export interface AppEnvStatus {
  name: string;
  description?: string;
  required: boolean;
  secret: boolean;
  configured: boolean;
  hasDefault: boolean;
}

export interface AppManifest {
  id: string;
  name: string;
  version: string;
  description: string;
  category: string;
  icon: string;
  website?: string;
  maintainer?: string;
  minDinhoOS?: string;
  notes?: string;
  services: Array<{
    name: string;
    image: string;
    ports?: Array<{ host: number; container: number; protocol?: string }>;
    env?: Array<{ name: string; description?: string; default?: string; required?: boolean; secret?: boolean; generate?: string }>;
  }>;
}

export interface AppInstall {
  id: string;
  manifestHash: string;
  installedAt: string;
  updatedAt: string;
  version: string;
  status: string;
  dataDir: string;
  project: string;
  autoStart: boolean;
  lastError?: string;
}

export interface AppView {
  manifest: AppManifest;
  installed: boolean;
  install?: AppInstall;
  status: "available" | "running" | "stopped" | "error";
  env: AppEnvStatus[];
  updateAvailable: boolean;
  containers?: string[];
}

export interface DisksResponse {
  devices: DiskDevice[];
  supportedFilesystems: string[];
  managedMountRoot: string;
}

export interface DiskDevice {
  name: string;
  kname: string;
  path: string;
  type: string;
  sizeBytes: number;
  model?: string;
  serial?: string;
  transport?: string;
  rotational: boolean;
  mountpoint?: string;
  fstype?: string;
  uuid?: string;
  label?: string;
  fsUsedBytes?: number;
  fsUsePercent?: number;
  children?: DiskDevice[];
}

export interface MountInfo {
  target: string;
  source: string;
  fstype: string;
  options: string;
  sizeBytes: number;
  usedBytes: number;
  availBytes: number;
  usePercent: number;
  managed: boolean;
}

export interface NetworkInterface {
  name: string;
  mac?: string;
  state: string;
  mtu: number;
  addresses: Array<{ family: string; address: string; prefixLen: number; scope?: string }>;
  rxBytes?: number;
  txBytes?: number;
  defaultRoute: boolean;
  virtual: boolean;
}

export interface NetworkStatus {
  hostname: string;
  interfaces: NetworkInterface[];
  routes: Array<{ destination: string; gateway?: string; device: string; protocol?: string; metric?: number }>;
  dns: { servers: string[]; search: string[]; source: string };
  defaultGateway?: string;
  primaryIp?: string;
  linkUp: boolean;
  helperAvailable: boolean;
}

export interface NetworkApplyResult {
  applied: boolean;
  rollbackAt: string;
  message: string;
  interface: string;
  previousDns?: string[];
}

export interface DiagnoseResult {
  target: string;
  reachable: boolean;
  packetsSent: number;
  packetsReceived: number;
  packetLossPercent: number;
  avgLatencyMs: number;
  output?: string;
}

export interface FileEntry {
  name: string;
  path: string;
  isDir: boolean;
  isSymlink: boolean;
  linkTarget?: string;
  size: number;
  modified: string;
  mode: string;
  uid?: number;
  gid?: number;
  editable: boolean;
}

export interface FileListing {
  path: string;
  parent: string;
  entries: FileEntry[];
}

export interface FileRoot {
  path: string;
  label: string;
}

export interface BackupRecord {
  id: string;
  createdAt: string;
  finishedAt: string;
  status: "running" | "success" | "failed";
  sources: string[];
  path: string;
  sizeBytes: number;
  sha256: string;
  kind: string;
  error?: string;
  verified: boolean;
  restoredAt?: string;
}

export interface BackupSchedule {
  id: string;
  cron: string;
  sources: string[];
  enabled: boolean;
  keep: number;
  createdAt: string;
  lastRun?: string;
  nextRun?: string;
  lastError?: string;
}

export interface ServiceUnit {
  name: string;
  description: string;
  load: string;
  active: string;
  sub: string;
}

export interface JournalEntry {
  time: string;
  priority: string;
  message: string;
  unit?: string;
  source?: string;
  pid?: string;
}

export interface AuditEvent {
  id: string;
  time: string;
  actor: string;
  action: string;
  target?: string;
  result: string;
  ip?: string;
  detail?: Record<string, unknown>;
  requestId?: string;
}

export interface UpdatePackage {
  name: string;
  current: string;
  new: string;
}

export interface UpdateInfo {
  checkedAt: string;
  available: number;
  packages: UpdatePackage[];
  lastSync?: string;
  pacmanAvailable: boolean;
}

export interface UpdatesResponse {
  info: UpdateInfo;
  history: UpdateRecord[];
  helperAvailable: boolean;
  rebootRequired: boolean;
}

export interface UpdateRecord {
  id: string;
  startedAt: string;
  finishedAt: string;
  status: string;
  packages?: string[];
  logPath?: string;
  error?: string;
  actor: string;
}

export interface UpdateJob {
  id: string;
  kind: string;
  status: string;
  startedAt: string;
  finishedAt?: string;
  logPath: string;
  error?: string;
  actor?: string;
}

export interface SessionInfo {
  id: string;
  current: boolean;
  createdAt: string;
  expiresAt: string;
  lastSeen: string;
  ip: string;
  userAgent: string;
}

export interface SecurityOverview {
  firewall: { available: boolean; enabled: boolean; rules: number; summary?: string; tables: number };
  ssh: { installed: boolean; active: boolean; passwordAuth: boolean; permitRootLogin: boolean; port?: number };
  helperAvailable: boolean;
  tls: boolean;
  failedLogins24h: number;
  activeSessions: number;
  activeUsers: number;
  warnings: string[];
  user: string;
  role: Role;
  sessionExpiresAt: string;
}

export interface Settings {
  loginBanner: string;
  backupKeep: number;
  updatedAt: string;
  updatedBy: string;
}

export interface SettingsResponse {
  settings: Settings;
  readOnly: {
    dataDir: string;
    appsDir: string;
    catalogDir: string;
    fileRoots: FileRoot[];
    secureCookies: boolean;
    version: string;
    sessionIdleMinutes: number;
    sessionMaxHours: number;
  };
}

export interface SmartAttribute {
  id: number;
  name: string;
  value: number;
  worst: number;
  threshold: number;
  raw: string;
  failing: boolean;
}

export interface SmartInfo {
  device: string;
  available: boolean;
  healthy?: boolean;
  model?: string;
  serial?: string;
  temperatureC?: number;
  powerOnHours?: number;
  attributes?: SmartAttribute[];
  error?: string;
}

export interface ApiErrorShape {
  code: string;
  message: string;
}
