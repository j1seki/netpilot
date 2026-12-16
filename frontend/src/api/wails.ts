// Centralized frontend API client for Wails 3 backend services and types.

export interface BrandingInfo {
  name: string;
  id: string;
  version: string;
  description: string;
  vendor: string;
  copyright: string;
  supportUrl: string;
  windowTitle: string;
}

export interface EnvironmentDetails {
  runtimeOs: string;
  runtimeArch: string;
  kernelRelease: string;
  isVm: boolean;
  vmType: string;
  inferredHostOs: string;
  isElevated: boolean;
  hasSudo: boolean;
  physicalNicCount: number;
  virtualNicCount: number;
}

export interface CapabilityVerdict {
  id: string;
  name: string;
  category: string;
  status: string;
  reason: string;
}

export interface CapabilityReport {
  environment: EnvironmentDetails;
  capabilities: CapabilityVerdict[];
}

export interface ExecutionModeState {
  currentMode: 'LIVE' | 'DRY_RUN';
  description: string;
  allowsSystemMod: boolean;
  requiresRoot: boolean;
  activeWarning?: string;
}

export interface InterfaceInfo {
  name: string;
  label?: string;
  displayName?: string;
  ip: string;
  wanIp?: string;
  wanPending?: boolean;
  eligible?: boolean;
  isp?: string;
  location?: string;
  isUp: boolean;
  isHardware: boolean;
  isDefault: boolean;
  isVirtual: boolean;
  latencyRouterMs: number;
  latencyWebMs: number;
  rxMbps: number;
  txMbps: number;
  linkState: string;
  lastProbeAt?: string;
  rxLimitMbps?: number;
  txLimitMbps?: number;
  dataQuotaMb?: number;
  dataUsedMb?: number;
}

export interface ProcessInfo {
  pid: number;
  name: string;
  executable: string;
  iconHint: string;
  bytesSent: number;
  bytesReceived: number;
  currentMbps: number;
  networkMbps?: number;
  networkSource?: 'windows-etw' | 'linux-tcp' | 'netpilot';
  cpuPercent?: number;
  memoryBytes?: number;
  assignedNic: string;
  ruleMatched?: string;
  lastActive: string;
  socketCount?: number;
  customDns?: string;
  bandwidthLimitMbps?: number;
  dataQuotaMb?: number;
  dataUsedMb?: number;
  quotaExceeded?: boolean;
}

export interface ProcessRuleMatch {
  rule: RuleRecord;
  matchedBy: string;
  result: 'selected' | 'shadowed' | 'disabled';
}

export interface RuleRouteProbe {
  ruleId: string;
  preferred: string;
  fallback?: string;
  adapter: string;
  sourceIp: string;
  peer: string;
}

export interface ProcessInspection {
  at: string;
  process: ProcessInfo;
  sockets: { protocol: string; local: string; remote?: string }[];
  socketError?: string;
  dnsEndpoints: string[];
  systemResolvers: string[];
  ruleMatches: ProcessRuleMatch[];
  ruleDestination: string;
  ruleScope: 'system' | 'socks' | 'separate' | 'standby';
  savedRuleDns?: string;
  activityEnabled: boolean;
  activity: { at: string; protocol: string; destination: string; adapter: string; dnsQuestion?: string; ruleId?: string }[];
}

export interface DiagnosticMCPStatus {
  running: boolean;
  endpoint?: string;
  token?: string;
  certificate?: string;
  addresses: { ip: string; label: string; mode: 'loopback' | 'tailscale' | 'lan' }[];
}

export interface RuleRecord {
  id: string;
  appName: string;
  appPath: string;
  domainPattern: string;
  preferredInterface: string;
  fallbackInterface: string;
  priority: number;
  bandwidthLimitMbps: number;
  dataQuotaMb: number;
  dataUsedMb: number;
  customDns?: string;
  enabled: boolean;
}

export interface AdapterCapRecord {
  interfaceName: string;
  rxLimitMbps: number;
  txLimitMbps: number;
  dataQuotaMb: number;
  dataUsedMb: number;
  enabled: boolean;
}

export interface MonthlyUsageRecord {
  id: number;
  yearMonth: string;
  interfaceName: string;
  appName: string;
  bytesIn: number;
  bytesOut: number;
  rxMb: number;
  txMb: number;
  totalMb: number;
  updatedAt: string;
}

export interface MonthlySummary {
  yearMonth: string;
  totalRxMb: number;
  totalTxMb: number;
  totalMb: number;
  topApp?: string;
  topNic?: string;
}

export interface MonthlyHistoryResponse {
  records: MonthlyUsageRecord[];
  summaries: MonthlySummary[];
}

export type UsagePeriod = 'today' | 'week' | 'month' | 'all';

export interface UsageHistoryRecord {
  period: string;
  interfaceName: string;
  appName: string;
  bytesIn: number;
  bytesOut: number;
  rxMb: number;
  txMb: number;
  totalMb: number;
  updatedAt: string;
}

export interface UsageHistorySummary {
  period: string;
  totalRxMb: number;
  totalTxMb: number;
  totalMb: number;
}

export interface UsageHistoryResponse {
  period: UsagePeriod;
  from: string;
  to: string;
  records: UsageHistoryRecord[];
  summaries: UsageHistorySummary[];
  totalRxMb: number;
  totalTxMb: number;
  totalMb: number;
}

export interface NetMergeSlotStats {
  Name: string;
  Index: number;
  Present: boolean;
  State: string;
  State6: string;
  Weight: number;
  Weight6: number;
  Active: number;
  Total: number;
  RateIn: number;
  RateOut: number;
  LinkIn: number;
  LinkOut: number;
  LinkBytesIn?: number;
  LinkBytesOut?: number;
  BytesIn?: number;
  BytesOut?: number;
  LatencyMs?: number;
  JitterMs?: number;
  Failed: number;
  LimitMbps: number;
}

export type NetMergeEngineSource = 'builtin' | 'bundled' | 'release' | 'external';

export interface NetMergeBinaryInfo {
  path: string;
  trayPath?: string;
  customPath: string;
  engineSource?: NetMergeEngineSource;
  exists: boolean;
  source: NetMergeEngineSource | 'custom' | 'same-folder' | 'path' | 'system' | 'none';
  version: string;
  isValid: boolean;
  error?: string;
  bundledVersion?: string;
  releaseTag?: string;
}

export interface NotificationPreferences {
  desktop: boolean;
  links: boolean;
  quotas: boolean;
  updates: boolean;
}

export interface NotificationStatus {
  preferences: NotificationPreferences;
  platform: string;
  latest?: { title: string; body: string; at: string };
}

export type InternetCheck = '' | 'microsoft-apple' | 'alidns' | 'network' | 'custom';

export interface NetMergeConfig {
  autoPause: boolean;
  autoWeight: boolean;
  ipv6Mode: string;
  mtu: number;
  includeNics: string;
  rescanSec: number;
  socksAddress: string;
  weights: Record<string, number>;
  showConsole: boolean;
  autostart: boolean;
  engineSource?: NetMergeEngineSource;
  binaryPath?: string;
  routingMode?: 'speed' | 'backup';
  primaryAdapter?: string;
  secondaryAdapter?: string;
  closeAction?: 'minimize' | 'close';
  scheduling?: 'balanced' | 'low-latency';
  probeTargetsV4?: string[];
  probeTargetsV6?: string[];
  internetCheck?: InternetCheck;
  checkDns?: string[];
}

export interface NetMergeStatus {
  isRunning: boolean;
  pid: number;
  mode: string;
  routingMode?: 'speed' | 'backup';
  defaultAdapter?: string;
  activeAdapter?: string;
  activeUplink?: string;
  v6State: string;
  uptimeSec: number;
  autostart: boolean;
  socksRunning: boolean;
  socksAddress: string;
  config: NetMergeConfig;
  nics: NetMergeSlotStats[];
  limits: Record<string, number>;
  binary?: NetMergeBinaryInfo;
  runningVersion?: string;
  runningSource?: NetMergeEngineSource;
  runningMtu?: number;
  modeChangePending?: boolean;
  restartForMode?: boolean;
  systemAppRules?: boolean;
}

export function engineVersionLabel(status: NetMergeStatus | null) {
  if (!status) return 'Checking engine…';
  if (status.isRunning) {
    const source = status.runningSource === 'bundled' ? ' (bundled)' : status.runningSource === 'release' ? ' (downloaded)' : status.runningSource === 'external' ? ' (external)' : '';
    return status.runningVersion ? `Running: ${status.runningVersion}${source}` : 'Running: version not reported';
  }
  return `Selected: ${status.binary?.version || 'engine unavailable'}`;
}

export interface TTLSetting {
  id: string;
  kind: string;
  family: string;
  scope: string;
  interface?: string;
  interfaceIdx?: number;
  name: string;
  description: string;
  value: number | null;
  valueOrigin?: string;
  explicit: boolean;
  writable: boolean;
  writableReason?: string;
}

export interface TTLReport {
  schema: string;
  at: string;
  appVersion?: string;
  capabilities: {
    platform: string;
    supported: boolean;
    readable: boolean;
    notes: string[];
  };
  settings: TTLSetting[];
  elevated: boolean;
  elevationNote?: string;
  warnings?: string[];
}

export interface TTLOutcome {
  schema?: string;
  action: string;
  dryRun: boolean;
  applied?: number;
  failed?: number;
  changes: Array<{
    setting: any;
    from: number | null;
    to: number;
    outcome?: string;
    detail?: string;
    verified?: boolean;
    reverted?: boolean;
    error?: string;
  }>;
  rolledBack?: boolean;
  rollbackIncomplete?: boolean;
  rollbackDetail?: string[];
  notes?: string[];
  at: string;
}

export interface ScenarioAssertion {
  name: string;
  expected: string;
  actual: string;
  passed: boolean;
  detail?: string;
}

export interface ScenarioResult {
  id: string;
  name: string;
  category: string;
  description: string;
  status: 'PASS' | 'FAIL' | 'SKIPPED' | 'BLOCKED';
  durationMs: number;
  assertions?: ScenarioAssertion[];
  error?: string;
  affectsConnection?: boolean;
  disruptionWarning?: string;
}

export interface TestCaseResult {
  name: string;
  classification: string;
  status: 'PASS' | 'FAIL' | 'SKIPPED' | 'BLOCKED' | 'NOT RUN';
  durationMs: number;
  output?: string;
  reason?: string;
  affectsConnection?: boolean;
  disruptionWarning?: string;
}

export interface SuiteReport {
  suiteName?: string;
  suite?: string;
  targetOs: string;
  total: number;
  passed: number;
  failed: number;
  skipped: number;
  blocked: number;
  notRun: number;
  durationMs: number;
  cases: TestCaseResult[];
}

export interface UnifiedTestReport {
  schema: string;
  appVersion: string;
  safeMode: boolean;
  total: number;
  passed: number;
  failed: number;
  skipped: number;
  blocked: number;
  notRun: number;
  disruptiveCount: number;
  durationMs: number;
  suites: SuiteReport[];
  scenarios: ScenarioResult[];
  ranAt: string;
}

export interface InterfaceHealth {
  name: string;
  state: 'UP' | 'DEGRADED' | 'DOWN' | 'RECOVERING';
  consecutiveFailures: number;
  consecutiveSuccesses: number;
  lastProbeAt: string;
  lastLatencyMs: number;
  isFlapping: boolean;
  flapCount: number;
}

export interface LogEntry {
  timestamp: string;
  level: 'DEBUG' | 'INFO' | 'WARN' | 'ERROR';
  component: string;
  phase?: string;
  operationId?: string;
  operationName?: string;
  correlationId?: string;
  executionMode: string;
  targetPlatform: string;
  message: string;
  durationMs?: number;
  fields?: Record<string, any>;
  error?: string;
}

export interface TimeSeriesPoint {
  timestamp: string;
  totalRxMbps: number;
  totalTxMbps: number;
  byInterface: Record<string, number>;
}

export interface AnalyticsSnapshot {
  nics: any[];
  apps: any[];
  latestPoint: TimeSeriesPoint;
  history: TimeSeriesPoint[];
}

export interface PingResult {
  host: string;
  sent: number;
  received: number;
  packetLoss: number;
  minMs: number;
  avgMs: number;
  maxMs: number;
  durationMs: number;
  output?: string;
  error?: string;
}

export interface DNSResult {
  host: string;
  type: string;
  records: string[];
  durationMs: number;
  error?: string;
}

export interface PortResult {
  host: string;
  port: number;
  open: boolean;
  latencyMs: number;
  error?: string;
}

export interface AdapterLabelRecord {
  interfaceName: string;
  label: string;
  updatedAt?: string;
}

export interface ResetUsageResult {
  adapterCounters: number;
  dailyRows: number;
  monthlyRows: number;
}

export interface ConfigImportResult {
  rulesImported: number;
  adapterCapsImported: number;
  labelsImported: number;
  netMergeImported: boolean;
  speedLimitsImported: number;
}

export interface ConfigBundle {
  schema: string;
  version: number;
  exportedAt: string;
  appVersion: string;
  rules: RuleRecord[];
  adapterCaps: AdapterCapRecord[];
  adapterLabels?: AdapterLabelRecord[];
  speedLimits?: Record<string, number>;
  netMerge?: NetMergeConfig;
}

// The desktop asset server owns /api. Never replay a write after a
// dropped response. It may already have changed routing or saved a file.
async function requestApi(endpoint: string, options?: RequestInit): Promise<Response> {
  let response: Response;
  try {
    response = await fetch(`/api/${endpoint}`, options);
  } catch {
    const retry = options?.method && options.method !== 'GET' ? ' Check the current state before retrying.' : '';
    throw new Error(`Could not reach NetPilot for ${endpoint.split('?')[0]}.${retry}`);
  }
  if (!response.ok) {
    const body = await response.json().catch(() => null);
    throw new Error(body?.error || `NetPilot could not complete ${endpoint.split('?')[0]} (HTTP ${response.status}).`);
  }
  return response;
}

async function fetchApi<T>(endpoint: string, options?: RequestInit): Promise<T | null> {
  const response = await requestApi(endpoint, options);
  if (response.status === 204) return null;
  return response.json() as Promise<T>;
}

function requireApi<T>(res: T | null, endpoint: string): T {
  if (res === null || res === undefined) {
    throw new Error(`NetPilot returned no data for ${endpoint}.`);
  }
  return res;
}

export interface HotspotState {
  enabled: boolean;
  autoApply: boolean;
  profile: string;
  adapters: string[];
  mtu: number;
  appliedAt?: string;
  note?: string;
  prevMtu?: number;
  prevIpv6?: string;
}

export interface HotspotProfile {
  id: string;
  name: string;
  description: string;
  mtu: number;
  ipv6Mode: string;
}

export interface MobileTunnelSettings {
  mtu: number;
  ipv6Mode: string;
  scheduling: 'balanced' | 'low-latency';
  probeTargetsV4?: string[];
  probeTargetsV6?: string[];
  internetCheck?: InternetCheck;
  checkDns?: string[];
}

export interface MobileSettingsRequest extends MobileTunnelSettings {
  expected?: MobileTunnelSettings;
  adapter: string;
  autoApply: boolean;
  profile: string;
}

export interface HotspotStatus {
  status: HotspotState;
  defaults: MobileTunnelSettings;
  adapters: string[];
  profiles: HotspotProfile[];
  available: boolean;
}

export interface SpeedtestResult {
  adapter: string;
  downMbps: number;
  upMbps: number;
  idleMs: number;
  loadedMs: number;
  bufferbloatMs: number;
  grade: string;
  error?: string;
}

export interface SpeedtestRequest {
  id?: string;
  adapters?: string[];
  durationSec?: number;
  streams?: number;
  downUrl?: string;
  upUrl?: string;
  pingUrl?: string;
  maxMB?: number;
  includeMerged?: boolean;
}

export interface ConnectionProfile {
  id: string;
  name: string;
  description?: string;
  netMerge: NetMergeConfig;
  hotspotProfile?: string;
  builtin?: boolean;
  createdAt?: string;
  updatedAt?: string;
}

export type UpdateChannel = 'stable' | 'beta';
export type UpdateState = 'idle' | 'checking' | 'available' | 'downloading' | 'installing' | 'restarting' | 'ready' | 'error';

export interface UpdateStatus {
  current: string;
  channel: UpdateChannel;
  autoCheck: boolean;
  latest: string;
  releaseName?: string;
  prerelease: boolean;
  publishedAt?: string | null;
  updateAvailable: boolean;
  releasesUrl: string;
  checkedAt?: string | null;
  state: UpdateState;
  assetName?: string;
  assetSize?: number;
  downloaded?: number;
  progress?: number;
  checksumVerified: boolean;
  installSupported: boolean;
  installNote?: string;
  message?: string;
  error?: string;
}

export interface TelemetryPayload {
  at: string;
  interfaces: InterfaceInfo[];
  netMerge: NetMergeStatus;
  hotspot: HotspotState;
  mode: ExecutionModeState;
  notification?: NotificationStatus['latest'];
}

export const api = {
  async copyText(text: string): Promise<void> {
    if (navigator.clipboard?.writeText) {
      try {
        await navigator.clipboard.writeText(text);
        return;
      } catch {
        // WebKit can deny the browser clipboard even inside a desktop app.
      }
    }
    const response = await fetchApi<{ copied: boolean }>('clipboard/copy', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ text }),
    });
    if (!response?.copied) throw new Error('Clipboard unavailable');
  },


  async getTelemetry(): Promise<TelemetryPayload> {
    return requireApi(await fetchApi<TelemetryPayload>('telemetry'), 'telemetry');
  },

  async getBranding(): Promise<BrandingInfo> {
    const res = await fetchApi<BrandingInfo>('branding');
    return requireApi(res, 'branding');
  },

  async getCapabilities(): Promise<CapabilityReport> {
    const res = await fetchApi<CapabilityReport>('capabilities');
    return requireApi(res, 'capabilities');
  },

  async getExecutionMode(): Promise<ExecutionModeState> {
    const res = await fetchApi<ExecutionModeState>('mode');
    return requireApi(res, 'mode');
  },

  async setExecutionMode(mode: 'LIVE' | 'DRY_RUN', forceLive: boolean): Promise<ExecutionModeState> {
    const res = await fetchApi<ExecutionModeState>('mode', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ mode, forceLive }),
    });
    return requireApi(res, 'mode');
  },

  async getInterfaces(showWan = false): Promise<InterfaceInfo[]> {
    const res = await fetchApi<InterfaceInfo[]>(showWan ? 'interfaces?wan=1' : 'interfaces');
    return requireApi(res, 'interfaces');
  },

  async getApplications(): Promise<ProcessInfo[]> {
    const res = await fetchApi<ProcessInfo[]>('applications');
    return requireApi(res, 'applications');
  },

  async getProcessTrafficStatus(): Promise<{ source?: ProcessInfo['networkSource']; detail: string }> {
    const res = await fetchApi<{ source?: ProcessInfo['networkSource']; detail: string }>('applications/traffic');
    return requireApi(res, 'applications/traffic');
  },

  async getDiagnosticMCP(): Promise<DiagnosticMCPStatus> {
    const res = await fetchApi<DiagnosticMCPStatus>('diagnostics/mcp');
    return requireApi(res, 'diagnostics/mcp');
  },

  async setDiagnosticMCP(enabled: boolean, address: string): Promise<DiagnosticMCPStatus> {
    const res = await fetchApi<DiagnosticMCPStatus>('diagnostics/mcp', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ enabled, address }),
    });
    return requireApi(res, 'diagnostics/mcp');
  },

  async inspectApplication(process: Pick<ProcessInfo, 'pid' | 'name' | 'executable'>, signal: AbortSignal, destination = ''): Promise<ProcessInspection> {
    const { pid, name, executable } = process;
    const res = await fetchApi<ProcessInspection>('applications/inspect', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ pid, name, executable, destination }),
      signal,
    });
    return requireApi(res, 'applications/inspect');
  },

  async testApplicationRule(process: Pick<ProcessInfo, 'pid' | 'name' | 'executable'>, destination: string): Promise<RuleRouteProbe> {
    const { pid, name, executable } = process;
    const res = await fetchApi<RuleRouteProbe>('applications/test-route', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ pid, name, executable, destination }),
    });
    return requireApi(res, 'applications/test-route');
  },

  async getRules(): Promise<RuleRecord[]> {
    const res = await fetchApi<RuleRecord[]>('rules');
    return requireApi(res, 'rules');
  },

  async saveRule(rule: RuleRecord): Promise<void> {
    await fetchApi<void>('rules', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify(rule),
    });
  },

  async resetRuleUsage(id: string): Promise<void> {
    await fetchApi('rules/reset-usage', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ id }),
    });
  },

  async deleteRule(id: string): Promise<void> {
    await fetchApi<void>(`rules?id=${encodeURIComponent(id)}`, {
      method: 'DELETE',
    });
  },

  async runAllScenarios(): Promise<ScenarioResult[]> {
    const res = await fetchApi<ScenarioResult[]>('scenarios');
    return requireApi(res, 'scenarios');
  },

  async runPlatformSuite(suite: string): Promise<SuiteReport> {
    const res = await fetchApi<SuiteReport>(`suite?suite=${encodeURIComponent(suite)}`);
    return requireApi(res, `suite?suite=${suite}`);
  },

  async runAllUnified(adapter = '', skipDisruptive = false): Promise<UnifiedTestReport> {
    const res = await fetchApi<UnifiedTestReport>('testrunner/run-all', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ adapter, skipDisruptive }),
    });
    return requireApi(res, 'testrunner/run-all');
  },

  async saveExport(kind: 'tests' | 'diagnostics' | 'config' | 'usage', report: unknown): Promise<boolean> {
    const csv = kind === 'usage';
    const desktop = location.protocol === 'wails:' || location.hostname === 'wails.localhost' || location.hostname === 'wails';
    if (desktop) {
      const res = await fetchApi<{ saved: boolean }>('files/export', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify(csv ? { kind, csv: report } : { kind, report }),
      });
      return requireApi(res, 'files/export').saved;
    }
    const blob = new Blob([csv ? String(report) : JSON.stringify(report, null, 2)], {
      type: csv ? 'text/csv;charset=utf-8' : 'application/json',
    });
    const link = document.createElement('a');
    link.href = URL.createObjectURL(blob);
    link.download = `netpilot-${kind}-${new Date().toISOString().slice(0, 10)}.${csv ? 'csv' : 'json'}`;
    document.body.appendChild(link);
    link.click();
    link.remove();
    setTimeout(() => URL.revokeObjectURL(link.href), 1000);
    return true;
  },

  async getFailoverStatus(): Promise<InterfaceHealth[]> {
    const res = await fetchApi<InterfaceHealth[]>('failover');
    return requireApi(res, 'failover');
  },

  async queryLogs(opts: any): Promise<LogEntry[]> {
    const params = new URLSearchParams();
    if (opts.level) params.set('level', opts.level);
    if (opts.component) params.set('component', opts.component);
    if (opts.searchText) params.set('search', opts.searchText);
    if (opts.errorsOnly) params.set('errorsOnly', 'true');
    const res = await fetchApi<LogEntry[]>(`logs?${params.toString()}`);
    return requireApi(res, `logs?${params.toString()}`);
  },

  async getAnalytics(): Promise<AnalyticsSnapshot> {
    const res = await fetchApi<AnalyticsSnapshot>('analytics');
    return requireApi(res, 'analytics');
  },

  async exportDiagnosticReport(strictRedact: boolean): Promise<string> {
    return (await requestApi(`diagnostics?strict=${strictRedact}`)).text();
  },

  async getAdapterCaps(): Promise<AdapterCapRecord[]> {
    const res = await fetchApi<AdapterCapRecord[]>('adapter-caps');
    return requireApi(res, 'adapter-caps');
  },

  async updateAdapterQuota(adapter: string, change: { quotaMb: number } | { reset: true }): Promise<void> {
    await fetchApi('adapter-caps/quota', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ adapter, ...change }),
    });
  },

  async saveAdapterCap(cap: AdapterCapRecord): Promise<void> {
    await fetchApi<void>('adapter-caps', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify(cap),
    });
  },

  async getUsageHistory(period: UsagePeriod): Promise<UsageHistoryResponse> {
    const url = `usage-history?period=${encodeURIComponent(period)}`;
    const res = await fetchApi<UsageHistoryResponse>(url);
    return requireApi(res, url);
  },

  async getMonthlyHistory(month?: string): Promise<MonthlyHistoryResponse> {
    const url = month ? `monthly-history?month=${encodeURIComponent(month)}` : 'monthly-history';
    const res = await fetchApi<MonthlyHistoryResponse>(url);
    return requireApi(res, url);
  },

  exportMonthlyCsvUrl(month?: string): string {
    return month ? `/api/monthly-history/export?month=${encodeURIComponent(month)}` : '/api/monthly-history/export';
  },

  async exportMonthlyCsvText(month?: string): Promise<string> {
    const suffix = month ? `monthly-history/export?month=${encodeURIComponent(month)}` : 'monthly-history/export';
    return (await requestApi(suffix)).text();
  },

  // Net-Merge Engine Integration
  async getNetMergeStatus(): Promise<NetMergeStatus> {
    const res = await fetchApi<NetMergeStatus>('netmerge/status');
    return requireApi(res, 'netmerge/status');
  },

  async toggleNetMerge(on: boolean): Promise<void> {
    await fetchApi<void>('netmerge/toggle', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ on }),
    });
  },

  async setNetMergeAutostart(enabled: boolean): Promise<void> {
    await fetchApi<void>('netmerge/autostart', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ enabled }),
    });
  },

  async setNetMergeLimit(adapter: string, mbps: number): Promise<void> {
    await fetchApi<void>('netmerge/limit', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ adapter, mbps }),
    });
  },

  async cleanupNetMerge(): Promise<void> {
    await fetchApi<void>('netmerge/cleanup', {
      method: 'POST',
    });
  },

  async controlNetMergeSocks(action: 'start' | 'stop', address?: string): Promise<void> {
    await fetchApi<void>('netmerge/socks', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ action, address }),
    });
  },

  async getNetMergeConfig(): Promise<NetMergeConfig> {
    const res = await fetchApi<NetMergeConfig>('netmerge/config');
    return requireApi(res, 'netmerge/config');
  },

  async updateTunnel(cfg: Partial<Pick<NetMergeConfig, 'ipv6Mode' | 'mtu' | 'autoWeight'>>): Promise<void> {
    await fetchApi<void>('netmerge/config', {
      method: 'PATCH',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify(cfg),
    });
  },

  async getNetMergeBinaryInfo(): Promise<NetMergeBinaryInfo> {
    const res = await fetchApi<NetMergeBinaryInfo>('netmerge/binary');
    return requireApi(res, 'netmerge/binary');
  },

  async setNetMergeBinaryPath(path: string): Promise<NetMergeBinaryInfo> {
    const res = await fetchApi<NetMergeBinaryInfo>('netmerge/binary', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ path }),
    });
    if (res) return res;
    throw new Error('Failed to set net-merge binary path');
  },

  async setNetMergeEngineSource(source: NetMergeEngineSource, path: string = ''): Promise<NetMergeBinaryInfo> {
    const res = await fetchApi<NetMergeBinaryInfo>('netmerge/binary', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ source, path }),
    });
    if (res) return res;
    throw new Error('Failed to update net-merge engine source');
  },

  async getNetMergeReleases(): Promise<string[]> {
    return requireApi(await fetchApi<string[]>('netmerge/releases'), 'netmerge/releases');
  },

  async installNetMergeRelease(tag: string): Promise<NetMergeBinaryInfo> {
    return requireApi(await fetchApi<NetMergeBinaryInfo>('netmerge/releases', {
      method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ tag }),
    }), 'netmerge/releases');
  },

  async setNetMergeRoutingMode(mode: 'speed' | 'backup', primary: string = '', secondary: string = ''): Promise<void> {
    await fetchApi<void>('netmerge/routing-mode', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ mode, primary, secondary }),
    });
  },

  async getCloseAction(): Promise<'minimize' | 'close'> {
    const res = await fetchApi<{ closeAction: 'minimize' | 'close' }>('system/close-action');
    return requireApi(res, 'system/close-action').closeAction;
  },

  async setCloseAction(action: 'minimize' | 'close'): Promise<'minimize' | 'close'> {
    const res = await fetchApi<{ closeAction: 'minimize' | 'close' }>('system/close-action', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ action }),
    });
    return requireApi(res, 'system/close-action').closeAction;
  },

  async setConsoleVisible(show: boolean): Promise<void> {
    await fetchApi<void>('system/console', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ show }),
    });
  },

  // Network tools (ping, DNS, TCP port check, Wake-on-LAN)
  async pingHost(host: string, count: number = 4, timeoutMs: number = 1000): Promise<PingResult> {
    const res = await fetchApi<PingResult>('tools/ping', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ host, count, timeoutMs }),
    });
    return requireApi(res, 'tools/ping');
  },

  async lookupDns(host: string, recordType: string = 'A'): Promise<DNSResult> {
    const res = await fetchApi<DNSResult>('tools/dns', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ host, type: recordType }),
    });
    return requireApi(res, 'tools/dns');
  },

  async checkTcpPort(host: string, port: number, timeoutMs: number = 3000): Promise<PortResult> {
    const res = await fetchApi<PortResult>('tools/port', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ host, port, timeoutMs }),
    });
    return requireApi(res, 'tools/port');
  },

  async wakeOnLan(mac: string, broadcast: string = '', port: number = 9): Promise<void> {
    await fetchApi<void>('tools/wol', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ mac, broadcast, port }),
    });
  },

  // Adapter friendly names
  async getAdapterLabels(): Promise<AdapterLabelRecord[]> {
    const res = await fetchApi<AdapterLabelRecord[]>('adapter-labels');
    return requireApi(res, 'adapter-labels');
  },

  async saveAdapterLabel(interfaceName: string, label: string): Promise<void> {
    await fetchApi<void>('adapter-labels', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ interfaceName, label }),
    });
  },

  async deleteAdapterLabel(interfaceName: string): Promise<void> {
    await fetchApi<void>(`adapter-labels?interface=${encodeURIComponent(interfaceName)}`, {
      method: 'DELETE',
    });
  },

  // Usage maintenance
  async resetDataUsage(scope: 'adapter' | 'daily' | 'monthly' | 'all', interfaceName: string = ''): Promise<ResetUsageResult> {
    const res = await fetchApi<ResetUsageResult>('usage/reset', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ scope, interface: interfaceName }),
    });
    return requireApi(res, 'usage/reset');
  },

  // Configuration backup & restore
  async exportConfigBundle(): Promise<ConfigBundle> {
    const res = await fetchApi<ConfigBundle>('config/export');
    return requireApi(res, 'config/export');
  },

  async previewConfigBundle(file: File): Promise<ConfigBundle> {
    if (file.size > 16 * 1024 * 1024) throw new Error('Choose a NetPilot configuration file of 16 MiB or less.');
    const res = await fetchApi<ConfigBundle>('config/preview', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: await file.text(),
    });
    return requireApi(res, 'config/preview');
  },

  async importConfigBundle(bundle: ConfigBundle): Promise<ConfigImportResult> {
    const res = await fetchApi<ConfigImportResult>('config/import', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify(bundle),
    });
    return requireApi(res, 'config/import');
  },

  // TTL & Hop Limit Management
  async inspectTTL(): Promise<TTLReport> {
    const res = await fetchApi<TTLReport>('ttl/inspect');
    return requireApi(res, 'ttl/inspect');
  },

  async applyTTL(req: {
    bumpIPv4: number;
    bumpIPv6: number;
    policy: string;
    ifaces: string[];
    dryRun: boolean;
  }): Promise<TTLOutcome> {
    const res = await fetchApi<TTLOutcome>('ttl/apply', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify(req),
    });
    return requireApi(res, 'ttl/apply');
  },

  async restoreTTL(dryRun: boolean = false): Promise<TTLOutcome> {
    const res = await fetchApi<TTLOutcome>('ttl/restore', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ dryRun }),
    });
    return requireApi(res, 'ttl/restore');
  },

  async getTTLHistory(): Promise<any[]> {
    const res = await fetchApi<any[]>('ttl/history');
    return requireApi(res, 'ttl/history');
  },

  // Hotspot / tethering
  async getHotspotStatus(): Promise<HotspotStatus> {
    const res = await fetchApi<HotspotStatus>('hotspot');
    return requireApi(res, 'hotspot');
  },

  async saveMobileSettings(settings: MobileSettingsRequest): Promise<HotspotState> {
    return requireApi(await fetchApi<HotspotState>('mobile/settings', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify(settings),
    }), 'mobile/settings');
  },

  async applyHotspot(profile: string, dryRun: boolean = false, adapters: string[] = []): Promise<HotspotState> {
    const res = await fetchApi<HotspotState>('hotspot/apply', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ profile, dryRun, adapters }),
    });
    return requireApi(res, 'hotspot/apply');
  },

  async resetHotspotDefaults(): Promise<HotspotState> {
    return requireApi(await fetchApi<HotspotState>('hotspot/defaults', { method: 'POST' }), 'hotspot/defaults');
  },

  async saveSchedulerSettings(scheduling: string, probeTargetsV4: string[], probeTargetsV6: string[]): Promise<NetMergeConfig> {
    return requireApi(await fetchApi<NetMergeConfig>('netmerge/scheduler', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ scheduling, probeTargetsV4, probeTargetsV6 }),
    }), 'netmerge/scheduler');
  },

  async revertHotspot(): Promise<HotspotState> {
    const res = await fetchApi<HotspotState>('hotspot/revert', { method: 'POST' });
    return requireApi(res, 'hotspot/revert');
  },

  async setHotspotAuto(enabled: boolean): Promise<HotspotState> {
    const res = await fetchApi<HotspotState>('hotspot/auto', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ enabled }),
    });
    return requireApi(res, 'hotspot/auto');
  },

  // Speedtest
  async runSpeedtest(req: SpeedtestRequest = {}): Promise<SpeedtestResult[]> {
    const res = await fetchApi<SpeedtestResult[]>('speedtest/run', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify(req),
    });
    return requireApi(res, 'speedtest/run');
  },

  async cancelSpeedtest(id: string): Promise<boolean> {
    const res = await fetchApi<{cancelled: boolean}>('speedtest/cancel', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ id }),
    });
    return requireApi(res, 'speedtest/cancel').cancelled;
  },

  // Connection profiles
  async getProfiles(): Promise<ConnectionProfile[]> {
    const res = await fetchApi<ConnectionProfile[]>('profiles');
    return requireApi(res, 'profiles');
  },

  async saveProfile(profile: ConnectionProfile): Promise<ConnectionProfile> {
    const res = await fetchApi<ConnectionProfile>('profiles', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify(profile),
    });
    return requireApi(res, 'profiles');
  },

  async deleteProfile(id: string): Promise<void> {
    await fetchApi<void>(`profiles?id=${encodeURIComponent(id)}`, { method: 'DELETE' });
  },

  async applyProfile(id: string): Promise<void> {
    await fetchApi<void>('profiles/apply', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ id }),
    });
  },

  // Updates & notifications
  async getUpdateStatus(): Promise<UpdateStatus> {
    const res = await fetchApi<UpdateStatus>('update/status');
    return requireApi(res, 'update/status');
  },

  async checkForUpdate(): Promise<UpdateStatus> {
    const res = await fetchApi<UpdateStatus>('update/check');
    return requireApi(res, 'update/check');
  },

  async setUpdateChannel(channel: UpdateChannel): Promise<UpdateStatus> {
    const res = await fetchApi<UpdateStatus>('update/settings', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ channel }),
    });
    return requireApi(res, 'update/settings');
  },

  async setAutoUpdateCheck(enabled: boolean): Promise<UpdateStatus> {
    const res = await fetchApi<UpdateStatus>('update/settings', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ autoCheck: enabled }),
    });
    return requireApi(res, 'update/settings');
  },

  async installUpdate(): Promise<UpdateStatus> {
    const res = await fetchApi<UpdateStatus>('update/install', { method: 'POST' });
    return requireApi(res, 'update/install');
  },

  async getNotifications(): Promise<NotificationStatus> {
    return requireApi(await fetchApi<NotificationStatus>('notifications'), 'notifications');
  },

  async saveNotifications(preferences: NotificationPreferences): Promise<NotificationStatus> {
    return requireApi(await fetchApi<NotificationStatus>('notifications', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify(preferences),
    }), 'notifications');
  },

  async openNotificationSettings(): Promise<void> {
    await fetchApi('notifications/system-settings', { method: 'POST' });
  },

  async sendTestNotification(): Promise<{ desktop: 'submitted' | 'off' | 'unavailable'; desktopError?: string }> {
    return requireApi(await fetchApi<{ desktop: 'submitted' | 'off' | 'unavailable'; desktopError?: string }>(
      'notifications/test', { method: 'POST' }), 'notifications/test');
  },
};

// Some embedded webviews buffer EventSource until the response finishes.
// The consumer checks for fresh frames and uses the snapshot endpoint as needed.
export function subscribeTelemetry(onEvent: (payload: TelemetryPayload) => void): () => void {
  // WebView2 buffers responses on Wails' private asset origin until EOF.
  if (window.location.hostname === 'wails.localhost' || typeof EventSource === 'undefined') return () => {};
  let stream: EventSource;
  try {
    stream = new EventSource('/api/events');
  } catch {
    return () => {};
  }
  stream.addEventListener('telemetry', event => {
    let payload: TelemetryPayload;
    try {
      payload = JSON.parse(event.data);
    } catch {
      return;
    }
    onEvent(payload);
  });
  return () => stream.close();
}
