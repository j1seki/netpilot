import React, { useEffect, useRef, useState } from 'react';
import {
  api,
  BrandingInfo,

  engineVersionLabel,
} from './api/wails';
import { useTelemetry } from './api/telemetry';
import { formatProcessRate } from './processes';
import { listenForDesktopTests } from './desktopTests';
import { NotificationBanner } from './components/Notifications';
import { Sparkline } from './components/Charts';
import { DashboardView } from './views/DashboardView';
import { NetMergeView } from './views/NetMergeView';
import { ConnectivityView } from './views/ConnectivityView';
import { RoutingRules } from './views/RoutingRules';
import { Analytics } from './views/Analytics';
import { TestDebug } from './views/TestDebug';
import { Tools } from './views/Tools';
import { Settings } from './views/Settings';
import { SimpleView } from './views/SimpleView';
import {
  GitMerge,
  ArrowDown,
  ArrowUp,
  LayoutDashboard,
  Split,
  BarChart2,
  Bug,
  Settings as SettingsIcon,
  Wrench,
  Zap,
  ShieldAlert,
  Smartphone,
} from 'lucide-react';

export type MainTab =
  | 'dashboard'
  | 'netmerge'
  | 'rules'
  | 'usage'
  | 'tools'
  | 'test-suite'
  | 'settings'
  | 'connectivity';

const MAIN_TABS: MainTab[] = ['dashboard', 'netmerge', 'rules', 'usage', 'tools', 'test-suite', 'settings', 'connectivity'];
const requestedTab = new URLSearchParams(window.location.search).get('tab');
const openTTL = requestedTab === 'ttl';
const viewPreference = 'netpilot.viewMode';
type ViewMode = 'simple' | 'advanced';

function initialTab(): MainTab {
  // Deep links are handy for docs and for jumping straight to a page:
  // index.html?tab=usage#/usage-style URLs from the tray/docs.
  const requested = requestedTab as MainTab | null;
  if (openTTL) return 'connectivity';
  return requested && MAIN_TABS.includes(requested) ? requested : 'dashboard';
}

function initialView(): ViewMode {
  if (openTTL || MAIN_TABS.includes(requestedTab as MainTab)) return 'advanced';
  try {
    return localStorage.getItem(viewPreference) === 'advanced' ? 'advanced' : 'simple';
  } catch {
    return 'simple';
  }
}

export const App: React.FC = () => {
  useEffect(listenForDesktopTests, []);
  const startTab = initialTab();
  const [currentTab, setCurrentTab] = useState<MainTab>(startTab);
  const [view, setView] = useState(initialView);
  const [advancedMounted, setAdvancedMounted] = useState(() => view === 'advanced');
  const [branding, setBranding] = useState<BrandingInfo | null>(null);
  const telemetry = useTelemetry();
  const { status: netMergeStatus, history, dryRun } = telemetry;
  const advancedContent = useRef<HTMLElement>(null);
  const [visitedTabs, setVisitedTabs] = useState<Record<MainTab, boolean>>({
    dashboard: startTab === 'dashboard',
    netmerge: startTab === 'netmerge',
    rules: startTab === 'rules',
    usage: startTab === 'usage',
    tools: startTab === 'tools',
    'test-suite': startTab === 'test-suite',
    settings: startTab === 'settings',
    connectivity: startTab === 'connectivity',
  });

  useEffect(() => {
    let disposed = false;
    api.getBranding().then(result => { if (!disposed) setBranding(result); }).catch(() => {});
    return () => { disposed = true; };
  }, []);

  const switchTab = (tab: MainTab) => {
    if (tab !== currentTab) advancedContent.current?.scrollTo(0, 0);
    setCurrentTab(tab);
    setVisitedTabs(prev => ({ ...prev, [tab]: true }));
  };

  const changeView = (next: ViewMode) => {
    if (next === 'advanced') setAdvancedMounted(true);
    setView(next);
    try { localStorage.setItem(viewPreference, next); } catch { /* storage may be disabled */ }
  };

  const openAdvanced = (tab: MainTab) => {
    switchTab(tab);
    changeView('advanced');
  };

  const viewSwitch = (
    <div className="view-switch" role="group" aria-label="Workspace view">
      <button type="button" className="app-nav-link" aria-pressed={view === 'simple'} onClick={() => changeView('simple')}>Simple</button>
      <button type="button" className="app-nav-link" aria-pressed={view === 'advanced'} onClick={() => changeView('advanced')}>Advanced</button>
    </div>
  );

  const current = history[history.length - 1]?.host;
  const isMergeRunning = netMergeStatus?.isRunning ?? false;
  const routingMode = netMergeStatus?.routingMode || netMergeStatus?.config?.routingMode || 'speed';
  const statusText = telemetry.error ? 'Status unavailable' : !netMergeStatus ? 'Checking status…'
    : isMergeRunning ? 'Net-Merge active' : netMergeStatus.socksRunning ? 'SOCKS5 active'
    : dryRun ? 'Dry-Run' : 'Standby · System Default';

  const navItems: { id: MainTab; label: string; icon: React.ReactNode }[] = [
    { id: 'dashboard', label: 'Systems', icon: <LayoutDashboard size={13} /> },
    { id: 'netmerge', label: 'Net-Merge', icon: <GitMerge size={13} /> },
    { id: 'connectivity', label: 'Mobile', icon: <Smartphone size={13} /> },
    { id: 'rules', label: 'Rules', icon: <Split size={13} /> },
    { id: 'usage', label: 'Metrics', icon: <BarChart2 size={13} /> },
    { id: 'tools', label: 'Tools', icon: <Wrench size={13} /> },
    { id: 'test-suite', label: 'Diagnostics', icon: <Bug size={13} /> },
    { id: 'settings', label: 'Settings', icon: <SettingsIcon size={13} /> },
  ];

  return (
    <div className="app-shell">
      <NotificationBanner latest={telemetry.data?.notification} />
      <header className="app-header">
        <div className="app-brand">
          <span aria-hidden="true" className="app-brand-icon"><GitMerge size={18} /></span>
          <div>
            <div className="app-brand-status">
              <strong>{branding?.name || 'NetPilot'}</strong>
              <span className={`status-pill ${telemetry.error ? 'fail' : isMergeRunning ? 'pass' : 'blocked'}`}>
                <span className={`beszel-dot ${isMergeRunning && !telemetry.error ? 'online' : 'standby'}`} />
                {statusText}
              </span>
              {isMergeRunning && !telemetry.error && <span className="app-routing-mode">
                {routingMode === 'backup' ? <ShieldAlert size={12} /> : <Zap size={12} />}
                {routingMode === 'backup' ? 'Backup' : 'Speed'}
              </span>}
            </div>
            <div className="engine-version">{engineVersionLabel(netMergeStatus)}</div>
          </div>
        </div>
        <div className="app-bandwidth font-mono" aria-label="Adapter traffic">
          <div className="app-trend" aria-hidden="true">
            <Sparkline data={history.slice(-22).map(point => point.host.rx)} color="var(--text-info)" width={82} height={20} />
          </div>
          <span className="app-bandwidth-rate" aria-label="Download"><ArrowDown size={13} />{formatProcessRate(current?.rx)}</span>
          <span className="app-bandwidth-rate" aria-label="Upload"><ArrowUp size={13} />{formatProcessRate(current?.tx)}</span>
        </div>
        {viewSwitch}
        {view === 'advanced' && <nav className="app-nav" aria-label="Main navigation">
          {navItems.map(item => {
            const active = currentTab === item.id;
            return (
              <button
                type="button"
                className="app-nav-link"
                key={item.id}
                aria-current={active ? 'page' : undefined}
                onClick={() => switchTab(item.id)}
              >
                {item.icon}
                <span>{item.label}</span>
              </button>
            );
          })}
        </nav>}
      </header>
      {telemetry.error && <div className="status-error" role="alert">{telemetry.error} Displayed values may be out of date.</div>}

      {view === 'simple' && <SimpleView telemetry={telemetry} openAdvanced={openAdvanced} />}
      {advancedMounted && <main ref={advancedContent} className="app-content" hidden={view !== 'advanced'}>
        {visitedTabs.dashboard && <div hidden={currentTab !== 'dashboard'}>
          <DashboardView telemetry={telemetry} active={view === 'advanced' && currentTab === 'dashboard'} />
        </div>}
        {visitedTabs.netmerge && (
          <div hidden={currentTab !== 'netmerge'}>
            <NetMergeView telemetry={telemetry} active={view === 'advanced' && currentTab === 'netmerge'} />
          </div>
        )}
        {visitedTabs.connectivity && (
          <div hidden={currentTab !== 'connectivity'}>
            <ConnectivityView telemetry={telemetry} active={view === 'advanced' && currentTab === 'connectivity'} initialTTL={openTTL} />
          </div>
        )}
        {visitedTabs.rules && (
          <div hidden={currentTab !== 'rules'}>
            <RoutingRules telemetry={telemetry} active={view === 'advanced' && currentTab === 'rules'} goToProcesses={() => switchTab('dashboard')} />
          </div>
        )}
        {visitedTabs.usage && (
          <div hidden={currentTab !== 'usage'}>
            <Analytics telemetry={telemetry} active={view === 'advanced' && currentTab === 'usage'} />
          </div>
        )}
        {visitedTabs.tools && (
          <div hidden={currentTab !== 'tools'}>
            <Tools telemetry={telemetry} active={view === 'advanced' && currentTab === 'tools'} />
          </div>
        )}
        {visitedTabs['test-suite'] && (
          <div hidden={currentTab !== 'test-suite'}>
            <TestDebug telemetry={telemetry} active={view === 'advanced' && currentTab === 'test-suite'} />
          </div>
        )}
        {visitedTabs.settings && (
          <div hidden={currentTab !== 'settings'}>
            <Settings telemetry={telemetry} active={view === 'advanced' && currentTab === 'settings'} />
          </div>
        )}
      </main>}
    </div>
  );
};
