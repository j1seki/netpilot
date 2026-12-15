import type { LiveViewProps } from '../api/telemetry';
import React, { useEffect, useRef, useState } from 'react';
import {
  api,
  BrandingInfo,
  ConfigBundle,
  CapabilityReport,
  NetMergeBinaryInfo,
  NetMergeEngineSource,
} from '../api/wails';
import { Notifications } from '../components/Notifications';
import { UpdatePanel } from '../components/UpdatePanel';
import {
  Shield,
  Terminal,
  CheckCircle2,
  AlertCircle,
  RefreshCw,
  Cpu,
  Minimize2,
  PowerOff,
  Box,
  Download,
  Upload,
  HardDrive,
} from 'lucide-react';

export const Settings: React.FC<LiveViewProps> = ({ active, telemetry }) => {
  const [branding, setBranding] = useState<BrandingInfo | null>(null);
  const modeState = telemetry.data?.mode;
  const [changingMode, setChangingMode] = useState(false);
  const [capReport, setCapReport] = useState<CapabilityReport | null>(null);
  const [binInfo, setBinInfo] = useState<NetMergeBinaryInfo | null>(null);
  const [engineSource, setEngineSource] = useState<NetMergeEngineSource>('builtin');
  const [releaseTags, setReleaseTags] = useState<string[]>([]);
  const [releaseTag, setReleaseTag] = useState('');
  const [customPath, setCustomPath] = useState<string>('');
  const [closeAction, setCloseAction] = useState<'minimize' | 'close'>('minimize');
  const [showConsole, setShowConsole] = useState<boolean>(false);
  const [errorMsg, setErrorMsg] = useState<string>('');
  const [successMsg, setSuccessMsg] = useState<string>('');
  const [savingPath, setSavingPath] = useState<boolean>(false);
  const [configBusy, setConfigBusy] = useState<boolean>(false);
  const [pendingImport, setPendingImport] = useState<ConfigBundle | null>(null);
  const importInputRef = useRef<HTMLInputElement | null>(null);

  const loadAll = async () => {
    try {
      const [b, c, bin, ca] = await Promise.all([
        api.getBranding(),
        api.getCapabilities(),
        api.getNetMergeBinaryInfo(),
        api.getCloseAction(),
      ]);
      setBranding(b);
      setCapReport(c);
      setBinInfo(bin);
      setEngineSource(bin.engineSource || 'builtin');
      setCustomPath(bin.customPath || '');
      setCloseAction(ca || 'minimize');
      setErrorMsg('');
    } catch (err: any) {
      setErrorMsg(`Could not load settings: ${err?.message || String(err)}`);
    }
  };

  useEffect(() => {
    loadAll().catch((e) => console.error(e));
  }, []);

  const flashSuccess = (msg: string) => {
    setErrorMsg('');
    setSuccessMsg(msg);
    setTimeout(() => setSuccessMsg(''), 4000);
  };

  const handleCloseActionChange = async (action: 'minimize' | 'close') => {
    const previous = closeAction;
    setCloseAction(action);
    try {
      await api.setCloseAction(action);
      flashSuccess(
        action === 'minimize'
          ? 'Close button set to: Minimize to System Tray (Open NetPilot from tray).'
          : 'Close button set to: Close Application completely.'
      );
    } catch (err: any) {
      setCloseAction(previous);
      setErrorMsg(`Could not save close-button behavior: ${err?.message || String(err)}`);
    }
  };

  const handleSaveEngine = async () => {
    setSavingPath(true);
    setErrorMsg('');
    setSuccessMsg('');
    try {
      const updated = engineSource === 'release'
        ? await api.installNetMergeRelease(releaseTag)
        : await api.setNetMergeEngineSource(engineSource, engineSource === 'external' ? customPath.trim() : '');
      setBinInfo(updated);
      await telemetry.refresh();
      flashSuccess(`${updated.version} selected for the next start.`);
    } catch (err: any) {
      setErrorMsg(err.message || 'Could not change the selected engine.');
    } finally {
      setSavingPath(false);
    }
  };

  const loadReleases = async () => {
    setSavingPath(true);
    setErrorMsg('');
    try {
      const tags = await api.getNetMergeReleases();
      setReleaseTags(tags);
      setReleaseTag(tags.includes(binInfo?.releaseTag || '') ? binInfo!.releaseTag! : tags[0] || '');
      if (!tags.length) setErrorMsg('No verified releases are available for this platform.');
    } catch (err: any) {
      setErrorMsg(err.message || 'Could not fetch release versions.');
    } finally {
      setSavingPath(false);
    }
  };

  const handleModeSwitch = async (target: 'LIVE' | 'DRY_RUN') => {
    setErrorMsg('');
    try {
      setChangingMode(true);
      await api.setExecutionMode(target, true);
      await telemetry.refresh();
      flashSuccess(`Execution mode switched to ${target}.`);
    } catch (err: any) {
      setErrorMsg(err.message || 'Failed to switch mode');
    } finally {
      setChangingMode(false);
    }
  };

  const handleToggleConsole = async (checked: boolean) => {
    const previous = showConsole;
    setShowConsole(checked);
    try {
      await api.setConsoleVisible(checked);
    } catch (err: any) {
      setShowConsole(previous);
      setErrorMsg(`Could not change console visibility: ${err?.message || String(err)}`);
    }
  };

  const handleExportConfig = async () => {
    setConfigBusy(true);
    setErrorMsg('');
    try {
      const bundle = await api.exportConfigBundle();
      if (await api.saveExport('config', bundle)) {
        flashSuccess(`Exported ${bundle.rules.length} rules, ${Object.keys(bundle.speedLimits ?? {}).length} speed caps, ${bundle.adapterCaps.length} adapter quotas and ${bundle.adapterLabels?.length || 0} labels.`);
      }
    } catch (err: any) {
      setErrorMsg(`Configuration export failed: ${err?.message || String(err)}`);
    } finally {
      setConfigBusy(false);
    }
  };

  const handleImportFile = async (file: File | null) => {
    if (!file) return;
    setConfigBusy(true);
    setErrorMsg('');
    setSuccessMsg('');
    try {
      const text = await file.text();
      const bundle = JSON.parse(text);
      if (!bundle || typeof bundle !== 'object' || !Array.isArray(bundle.rules) || !Array.isArray(bundle.adapterCaps)) {
        throw new Error('This file is not a NetPilot configuration export.');
      }
      if (bundle.schema !== 'netpilot.config/v1' || bundle.version !== 1) {
        throw new Error('Choose a version 1 NetPilot configuration file.');
      }
      setPendingImport(bundle);
    } catch (err) {
      setErrorMsg(err instanceof Error ? err.message : String(err));
      setPendingImport(null);
    } finally {
      setConfigBusy(false);
      if (importInputRef.current) importInputRef.current.value = '';
    }
  };

  const confirmImport = async () => {
    if (!pendingImport) return;
    setConfigBusy(true);
    try {
      const result = await api.importConfigBundle(pendingImport);
      setPendingImport(null);
      await Promise.all([loadAll(), telemetry.refresh()]);
      flashSuccess(
        `Restored ${result.rulesImported} rules, ${result.speedLimitsImported} speed caps, ${result.adapterCapsImported} adapter quotas, ${result.labelsImported} labels` +
        (result.netMergeImported ? ' and net-merge settings.' : '.')
      );
    } catch (err: any) {
      setErrorMsg(`Configuration import failed: ${err?.message || String(err)}`);
    } finally {
      setConfigBusy(false);
      if (importInputRef.current) importInputRef.current.value = '';
    }
  };

  return (
    <div style={{ display: 'flex', flexDirection: 'column', gap: '14px' }}>
      {errorMsg && (
        <div
          style={{
            padding: '10px 14px',
            borderRadius: '8px',
            background: 'rgba(244, 63, 94, 0.14)',
            border: '1px solid rgba(244, 63, 94, 0.35)',
            color: 'var(--text-danger)',
            fontSize: '12px',
            display: 'flex',
            alignItems: 'center',
            gap: '8px',
          }}
        >
          <AlertCircle size={15} />
          <span>{errorMsg}</span>
        </div>
      )}

      {successMsg && (
        <div
          style={{
            padding: '10px 14px',
            borderRadius: '8px',
            background: 'rgba(16, 185, 129, 0.14)',
            border: '1px solid rgba(16, 185, 129, 0.35)',
            color: 'var(--text-success)',
            fontSize: '12px',
            display: 'flex',
            alignItems: 'center',
            gap: '8px',
          }}
        >
          <CheckCircle2 size={15} />
          <span>{successMsg}</span>
        </div>
      )}

      {/* Automatic Updates: stable vs beta channel, checksum-verified install */}
      <UpdatePanel active={active} />
      <Notifications />

      {/* Window & System Tray Behavior Settings */}
      <div className="card" style={{ marginBottom: 0 }}>
        <div className="card-title">
          <div style={{ display: 'flex', alignItems: 'center', gap: '8px' }}>
            <Minimize2 size={15} color="var(--accent-primary)" />
            <span>Window & System Tray Behavior</span>
          </div>
          <span className="status-pill pass">
            {closeAction === 'minimize' ? 'DEFAULT: MINIMIZE TO TRAY' : 'CLOSE APP'}
          </span>
        </div>

        <p style={{ fontSize: '12px', color: 'var(--text-secondary)', marginBottom: '12px' }}>
          Choose what happens when you click the window close (X) button. By default, NetPilot minimizes to the system tray so you can reopen NetPilot from the tray at any time.
        </p>

        <div className="grid-2" style={{ gap: '12px' }}>
          <div
            onClick={() => handleCloseActionChange('minimize')}
            style={{
              padding: '14px 16px',
              borderRadius: '8px',
              cursor: 'pointer',
              background: closeAction === 'minimize' ? 'rgba(16, 185, 129, 0.08)' : 'var(--bg-primary)',
              border: `1px solid ${closeAction === 'minimize' ? 'var(--accent-primary)' : 'var(--border-control)'}`,
              display: 'flex',
              flexDirection: 'column',
              gap: '6px',
            }}
          >
            <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center' }}>
              <div style={{ display: 'flex', alignItems: 'center', gap: '7px', fontWeight: 700, fontSize: '13px', color: 'var(--text-primary)' }}>
                <Minimize2 size={14} color="var(--accent-primary)" />
                <span>Minimize to System Tray (Default)</span>
              </div>
              {closeAction === 'minimize' && (
                <span className="status-pill pass">ACTIVE</span>
              )}
            </div>
            <div style={{ fontSize: '11.5px', color: 'var(--text-secondary)' }}>
              Clicking the close button hides the window to the system tray. Click the NetPilot tray icon or choose "Open NetPilot" from the tray menu to restore.
            </div>
          </div>

          <div
            onClick={() => handleCloseActionChange('close')}
            style={{
              padding: '14px 16px',
              borderRadius: '8px',
              cursor: 'pointer',
              background: closeAction === 'close' ? 'rgba(244, 63, 94, 0.08)' : 'var(--bg-primary)',
              border: `1px solid ${closeAction === 'close' ? 'var(--accent-danger)' : 'var(--border-control)'}`,
              display: 'flex',
              flexDirection: 'column',
              gap: '6px',
            }}
          >
            <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center' }}>
              <div style={{ display: 'flex', alignItems: 'center', gap: '7px', fontWeight: 700, fontSize: '13px', color: 'var(--text-primary)' }}>
                <PowerOff size={14} color="var(--accent-danger)" />
                <span>Quit / Close Application</span>
              </div>
              {closeAction === 'close' && (
                <span className="status-pill fail">ACTIVE</span>
              )}
            </div>
            <div style={{ fontSize: '11.5px', color: 'var(--text-secondary)' }}>
              Clicking the close button exits NetPilot completely instead of keeping it running in the system tray.
            </div>
          </div>
        </div>
      </div>

      {/* Engine version and source selection */}
      <div className="card" style={{ marginBottom: 0 }}>
        <div className="card-title">
          <div style={{ display: 'flex', alignItems: 'center', gap: '8px' }}>
            <Box size={15} color="var(--text-info)" />
            <span>Net-Merge Engine</span>
          </div>
          {binInfo && (
            <span className={`status-pill ${binInfo.isValid ? 'pass' : 'fail'}`}>
              {binInfo.isValid
                ? binInfo.engineSource === 'builtin'
                  ? 'NETPILOT ENGINE'
                  : 'ENGINE VERIFIED'
                : 'ENGINE UNAVAILABLE'}
            </span>
          )}
        </div>

        <p style={{ fontSize: '12px', color: 'var(--text-secondary)', marginBottom: '12px' }}>
          Upgrade or downgrade by selecting an official release. Stop net-merge and its SOCKS proxy before switching. The NetPilot engine is always available for Backup Failover and the in-app SOCKS proxy; official releases use Speed mode.
        </p>

        <div className="engine-summary" aria-live="polite">
          <div>Selected engine: <strong>{binInfo?.version || binInfo?.error || 'Checking…'}</strong></div>
          {binInfo?.bundledVersion && <div>Official release included with this build: <strong>{binInfo.bundledVersion}</strong></div>}
        </div>
        <div className="engine-actions">
          <label htmlFor="engine-source">Engine source</label>
          <select id="engine-source" value={engineSource} disabled={savingPath} onChange={e => setEngineSource(e.target.value as NetMergeEngineSource)}>
            <option value="builtin">NetPilot engine (Backup + Speed)</option>
            {binInfo?.bundledVersion && <option value="bundled">Bundled official release ({binInfo.bundledVersion})</option>}
            <option value="release">Download an official version</option>
            <option value="external">Choose an external executable</option>
          </select>
          {engineSource === 'release' && <>
            <button className="btn btn-secondary btn-sm" disabled={savingPath} onClick={loadReleases}><RefreshCw size={12} /> List releases</button>
            {releaseTags.length > 0 && <select aria-label="Official release version" value={releaseTag} disabled={savingPath} onChange={e => setReleaseTag(e.target.value)}>
              {releaseTags.map(tag => <option key={tag} value={tag}>{tag}</option>)}
            </select>}
          </>}
          {engineSource === 'external' && <input aria-label="Full path to net-merge executable" placeholder="Full path to net-merge executable" value={customPath} disabled={savingPath} onChange={e => setCustomPath(e.target.value)} />}
          <button className="btn btn-primary btn-sm" onClick={handleSaveEngine} disabled={savingPath || (engineSource === 'release' && !releaseTag) || (engineSource === 'external' && !customPath.trim())}>
            {savingPath ? 'Working…' : engineSource === 'release' ? 'Download & use' : 'Use this engine'}
          </button>
        </div>
      </div>

      {/* Configuration Backup & Restore */}
      <div className="card" style={{ marginBottom: 0 }}>
        <div className="card-title">
          <div style={{ display: 'flex', alignItems: 'center', gap: '8px' }}>
            <HardDrive size={15} color="var(--text-purple)" />
            <span>Configuration Backup & Restore</span>
          </div>
          <span className="status-pill pass">PORTABLE JSON</span>
        </div>

        <p style={{ fontSize: '12px', color: 'var(--text-secondary)', marginBottom: '12px' }}>
          Save rules, speed caps, adapter quotas, friendly names and tunnel settings as JSON.
          This file can contain application paths and network addresses. Keep it private.
        </p>

        {pendingImport && <section className="import-preview" aria-label="Review configuration">
          <strong>Review before importing</strong>
          <p>{pendingImport.rules.length} rules · {Object.keys(pendingImport.speedLimits ?? {}).length} speed caps · {pendingImport.adapterCaps.length} quotas · {pendingImport.adapterLabels?.length || 0} labels</p>
          <p>Matching rules and adapter settings, including usage counters, will be replaced. Other entries will be kept.
            {pendingImport.netMerge && ` Tunnel settings will switch to ${pendingImport.netMerge.routingMode === 'backup' ? 'Backup' : 'Speed'} with MTU ${pendingImport.netMerge.mtu}.`}</p>
          <div className="mobile-actions">
            <button type="button" className="btn btn-primary btn-sm" disabled={configBusy} onClick={confirmImport}>Confirm import</button>
            <button type="button" className="btn btn-secondary btn-sm" disabled={configBusy} onClick={() => setPendingImport(null)}>Cancel</button>
          </div>
        </section>}
        <div style={{ display: 'flex', gap: '8px', flexWrap: 'wrap' }}>
          <button
            className="btn btn-primary btn-sm"
            onClick={handleExportConfig}
            disabled={configBusy}
            style={{ display: 'flex', alignItems: 'center', gap: '5px' }}
          >
            <Download size={12} />
            {configBusy ? 'Working...' : 'Export Configuration'}
          </button>

          <button
            className="btn btn-secondary btn-sm"
            onClick={() => importInputRef.current?.click()}
            disabled={configBusy}
            style={{ display: 'flex', alignItems: 'center', gap: '5px' }}
          >
            <Upload size={12} />
            Import Configuration
          </button>

          <input
            ref={importInputRef}
            type="file"
            accept="application/json,.json"
            style={{ display: 'none' }}
            onChange={e => handleImportFile(e.target.files?.[0] || null)}
          />
        </div>
      </div>

      {/* Windows Console & Execution Mode */}
      <div className={capReport?.environment.runtimeOs === 'windows' ? 'grid-2' : ''} style={{ gap: '14px' }}>
        {capReport?.environment.runtimeOs === 'windows' && <div className="card" style={{ marginBottom: 0 }}>
          <div className="card-title">
            <div style={{ display: 'flex', alignItems: 'center', gap: '8px' }}>
              <Terminal size={15} color="var(--accent-warning)" />
              <span>Console & Silent Subprocess Control</span>
            </div>
          </div>

          <p style={{ fontSize: '11.5px', color: 'var(--text-secondary)', marginBottom: '12px' }}>
            Show the NetPilot console for troubleshooting. Background probes run in hidden windows.
          </p>

          <label
            style={{
              display: 'flex',
              alignItems: 'center',
              gap: '8px',
              fontSize: '12px',
              cursor: 'pointer',
              fontWeight: 500,
              color: 'var(--text-primary)',
            }}
          >
            <input
              type="checkbox"
              checked={showConsole}
              onChange={e => handleToggleConsole(e.target.checked)}
            />
            <span>Show debug console</span>
          </label>
        </div>}

        <div className="card" style={{ marginBottom: 0 }}>
          <div className="card-title">
            <div style={{ display: 'flex', alignItems: 'center', gap: '8px' }}>
              <Shield size={15} color="var(--accent-primary)" />
              <span>Execution Mode: {modeState?.currentMode}</span>
            </div>
          </div>

          <p style={{ fontSize: '11.5px', color: 'var(--text-secondary)', marginBottom: '12px' }}>
            {modeState?.description}
          </p>

          <div style={{ display: 'flex', gap: '8px' }}>
            {(['LIVE', 'DRY_RUN'] as const).map(m => (
              <button
                key={m}
                className={`btn btn-sm ${modeState?.currentMode === m ? 'btn-primary' : 'btn-secondary'}`}
                disabled={changingMode || !modeState}
                aria-pressed={modeState?.currentMode === m}
                onClick={() => { if (modeState?.currentMode !== m) void handleModeSwitch(m); }}
              >
                {m === 'LIVE' ? 'Live Mode (Default)' : 'Dry-Run Inspection'}
              </button>
            ))}
          </div>
        </div>
      </div>

      {/* Host & Capability Matrix */}
      <div className="card" style={{ marginBottom: 0 }}>
        <div className="card-title">
          <div style={{ display: 'flex', alignItems: 'center', gap: '8px' }}>
            <Cpu size={15} color="var(--text-info)" />
            <span>Runtime Environment & Branding</span>
          </div>
        </div>

        <div className="grid-2" style={{ fontSize: '12px', color: 'var(--text-secondary)' }}>
          <div style={{ display: 'flex', flexDirection: 'column', gap: '4px' }}>
            <div><strong style={{ color: 'var(--text-primary)' }}>Application:</strong> {branding?.name} v{branding?.version}</div>
            <div><strong style={{ color: 'var(--text-primary)' }}>Bundle ID:</strong> <span className="font-mono">{branding?.id}</span></div>
            <div><strong style={{ color: 'var(--text-primary)' }}>Embedded Engine:</strong> <span className="font-mono">net-merge + net-merge-tray</span></div>
          </div>
          {capReport && (
            <div style={{ display: 'flex', flexDirection: 'column', gap: '4px' }}>
              <div><strong style={{ color: 'var(--text-primary)' }}>OS / Arch:</strong> {capReport.environment.runtimeOs}/{capReport.environment.runtimeArch}</div>
              <div><strong style={{ color: 'var(--text-primary)' }}>Kernel:</strong> <span className="font-mono">{capReport.environment.kernelRelease}</span></div>
              <div><strong style={{ color: 'var(--text-primary)' }}>Privileges:</strong> {capReport.environment.isElevated ? 'Elevated (Admin/Root)' : 'Standard User'}</div>
            </div>
          )}
        </div>
      </div>
    </div>
  );
};
