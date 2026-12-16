import { useEffect, useState } from 'react';
import { api, type NetMergeStatus, type NetMergeConfig } from '../api/wails';
import { uplinkHealth, type LiveViewProps } from '../api/telemetry';
import { formatProcessRate } from '../processes';
import { AdapterQuota } from '../components/AdapterQuota';
import { NetMergeControl } from '../components/NetMergeControl';
import {
  RefreshCw,
  ShieldAlert,
  Sliders,
  Server,
  Zap,
  ArrowDown,
  ArrowUp,
} from 'lucide-react';

type PendingAction = 'tunnel' | 'proxy' | 'config' | 'mode' | 'autostart' | 'limit' | 'cleanup';
type Changes = Partial<Pick<NetMergeConfig, 'ipv6Mode' | 'mtu' | 'autoWeight'>>;

function ProbeState({ family, state }: { family: 'v4' | 'v6'; state: string }) {
  const tone = state === 'up' ? 'pass' : state === 'checking' ? 'warn' : state === 'no internet' ? 'fail' : 'blocked';
  return <span className={`status-pill ${tone}`}>{family}: {state || '—'}</span>;
}

export const NetMergeView = ({ active, telemetry }: LiveViewProps) => {
  const { status, interfaces, refresh, dryRun } = telemetry;
  const [configDraft, setConfigDraft] = useState<Changes>({});
  const [baseline, setBaseline] = useState<Changes>({});
  const [pending, setPending] = useState<PendingAction | null>(null);
  const [confirmCleanup, setConfirmCleanup] = useState(false);
  const [limitInputs, setLimitInputs] = useState<Record<string, string>>({});
  const [socksDraft, setSocksDraft] = useState<string | null>(null);
  const [feedback, setFeedback] = useState('');
  const [errorMsg, setErrorMsg] = useState('');
  const config = status ? { ...status.config, ...configDraft } : null;
  const socksAddr = status?.socksRunning ? status.socksAddress : socksDraft ?? config?.socksAddress ?? '127.0.0.1:1080';
  const isRunning = !!status?.isRunning;
  const disabled = !!pending || !status || !!telemetry.error;
  const liveDisabled = disabled || dryRun;
  const routingMode = config?.routingMode || 'speed';
  const canUseBackup = !config?.engineSource || config.engineSource === 'builtin';
  const osDefaultName = interfaces.find(i => i.isDefault && i.eligible)?.name;
  const names = (status?.nics ?? []).filter(n => n.Present).map(n => n.Name);
  const adapterNames = [...new Set([...names, config?.primaryAdapter, config?.secondaryAdapter].filter((name): name is string => !!name))];
  const label = (name: string) => {
    const link = interfaces.find(i => i.name === name);
    const title = link?.label ? `${link.label} (${name})` : name;
    return `${title}${!names.includes(name) ? ' · unavailable' : link?.isDefault ? ' · OS default' : ''}`;
  };

  useEffect(() => {
    if (!feedback) return;
    const timer = setTimeout(() => setFeedback(''), 4500);
    return () => clearTimeout(timer);
  }, [feedback]);

  const run = async (action: PendingAction, operation: () => Promise<unknown>, message: (next: NetMergeStatus) => string) => {
    if (disabled) return;
    setPending(action);
    setErrorMsg('');
    setFeedback('');
    try {
      await operation();
      const next = await refresh();
      if (next) setFeedback(message(next));
    } catch (err) {
      setErrorMsg(err instanceof Error ? err.message : String(err));
      await refresh();
    } finally {
      setPending(null);
    }
  };

  const handleToggle = () => run('tunnel', () => api.toggleNetMerge(!isRunning), next => {
    if (isRunning) return next.isRunning ? 'Stop requested. Waiting for the separate engine to close.'
      : 'Net-Merge stopped. System routing restored.';
    if (!next.isRunning) throw new Error('The engine exited before it could start routing.');
    return 'Net-Merge started.';
  });

  const handleSwitchRoutingMode = (mode: 'speed' | 'backup', primary = config?.primaryAdapter || '', secondary = config?.secondaryAdapter || '') =>
    run('mode', () => api.setNetMergeRoutingMode(mode, primary, secondary), next => {
      if (next.modeChangePending) return next.restartForMode
        ? 'Saved. Restart the separate engine from NetPilot to apply the change.'
        : 'Saved. Waiting for the tunnel to confirm the change…';
      return next.isRunning || next.socksRunning ? 'Routing updated for new connections.' : 'Saved for the next connection.';
    });

  const handleApplyLimit = (name: string) => {
    const mbps = Number(limitInputs[name]);
    return run('limit', async () => {
      if (!Number.isFinite(mbps) || (mbps !== 0 && mbps < 0.1) || mbps > 1_000_000) {
        throw new Error('Enter 0 for unlimited or a cap from 0.1 to 1,000,000 Mbit/s.');
      }
      await api.setNetMergeLimit(name, mbps);
      setLimitInputs(prev => {
        const next = { ...prev };
        delete next[name];
        return next;
      });
    }, () => mbps ? `Speed cap for ${name} set to ${mbps} Mbit/s.` : `Speed cap removed for ${name}.`);
  };

  const change = <K extends keyof Changes,>(key: K, value: Changes[K]) => {
    if (!status) return;
    const edits = { ...configDraft, [key]: value };
    const original = { [key]: status.config[key], ...baseline };
    if (value === status.config[key]) {
      delete edits[key];
      delete original[key];
    }
    setConfigDraft(edits);
    setBaseline(original);
    setErrorMsg('');
  };
  const discard = () => { setConfigDraft({}); setBaseline({}); };
  const changed = (Object.keys(baseline) as (keyof Changes)[]).some(k => baseline[k] !== status?.config[k]);
  const handleSaveConfig = () => run('config', async () => {
    if (!config || changed) return;
    if (!Number.isInteger(config.mtu) || config.mtu < 1280 || config.mtu > 65535) {
      throw new Error('Enter a virtual adapter MTU between 1280 and 65535.');
    }
    await api.updateTunnel(configDraft);
    discard();
  }, () => 'Tunnel parameters saved.');

  return (
    <div className="merge-page">
      {(errorMsg || feedback) && <div className={`merge-feedback mobile-message ${errorMsg ? 'mobile-error' : ''}`} role={errorMsg ? 'alert' : 'status'}>
        {errorMsg || feedback}
        <button type="button" className="btn btn-secondary btn-sm" onClick={() => { setErrorMsg(''); setFeedback(''); }}>Dismiss</button>
      </div>}
      <NetMergeControl
        running={isRunning}
        busy={pending === 'tunnel'}
        disabled={liveDisabled}
        statusLabel={!status ? 'Checking status…' : telemetry.error ? 'Status unavailable' : undefined}
        onToggle={() => void handleToggle()}
        summary={isRunning
          ? `${status?.routingMode === 'backup' ? status.activeAdapter : 'Speed'} · IPv6 ${status?.v6State || 'auto'} · Uptime ${status?.uptimeSec || 0}s`
          : dryRun ? 'Dry-Run is active. Enable Live Mode in Settings to start routing, change caps or manage startup.'
          : 'Your system controls the default route until you start Net-Merge.'}
        actions={<button type="button" className="btn btn-secondary" disabled={liveDisabled}
          onClick={() => void run('autostart', () => api.setNetMergeAutostart(!status?.autostart), next => `Sign-in autostart ${next.autostart ? 'enabled' : 'disabled'}.`)}
          title={status?.autostart ? 'Disable start at sign-in' : 'Enable start at sign-in'}>
          Autostart · {status?.autostart ? 'On' : 'Off'}
        </button>}
      />
      {status?.isRunning && <div className="merge-state">
        <strong>Running mode · {status.routingMode === 'backup' ? 'Backup' : 'Speed'}</strong>
        {status.restartForMode ? <span className="mobile-warning" role="status">{status.modeChangePending ? 'Saved mode differs from the running mode. ' : ''}
          Restart the separate engine from NetPilot after changes. Quit its own tray first if necessary.</span>
          : status.modeChangePending ? <span role="status">Waiting for the tunnel to confirm the saved mode…</span>
          : <span>Changes apply to new connections. Existing flows keep their original link.</span>}
        {!!status.runningMtu && status.runningMtu !== status.config.mtu &&
          <span className="mobile-warning">Restart the tunnel to use MTU {status.config.mtu}. The current MTU is {status.runningMtu}.</span>}
      </div>}

      {/* Mode Selection Card: Speed Mode vs Backup Mode */}
      <div className="grid-2" style={{ gap: '14px' }}>
        {/* Speed Mode Card */}
        <div
          className="card"
          style={{
            marginBottom: 0,
            border: `1px solid ${routingMode !== 'backup' ? 'var(--text-info)' : 'var(--border-color)'}`,
            background: routingMode !== 'backup' ? 'rgba(56, 189, 248, 0.05)' : 'var(--bg-card)',
            transition: 'all 0.14s ease',
          }}
        >
          <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', marginBottom: '8px' }}>
            <div style={{ display: 'flex', alignItems: 'center', gap: '8px' }}>
              <Zap size={16} color="var(--text-info)" />
              <span style={{ fontSize: '13.5px', fontWeight: 700, color: 'var(--text-primary)' }}>
                Speed Mode
              </span>
            </div>
            <button className="btn btn-secondary btn-sm" type="button" aria-pressed={routingMode !== 'backup'} disabled={disabled || routingMode !== 'backup'} onClick={() => handleSwitchRoutingMode('speed')}>
              {routingMode !== 'backup' ? 'Selected' : 'Use Speed'}
            </button>
          </div>
          <p style={{ fontSize: '11.5px', color: 'var(--text-secondary)', lineHeight: 1.5 }}>
            Spread new connections across healthy adapters. Parallel downloads can use multiple links, while a single connection stays on one link.
          </p>
          <p style={{ fontSize: '10.5px', color: 'var(--text-info)', marginTop: '8px', lineHeight: 1.5 }}>
            Automatic weighting uses measured performance to adjust the load on each adapter.
          </p>
        </div>

        {/* Backup Mode Card */}
        <div
          className="card"
          style={{
            marginBottom: 0,
            border: `1px solid ${routingMode === 'backup' ? 'var(--accent-warning)' : 'var(--border-color)'}`,
            background: routingMode === 'backup' ? 'rgba(245, 158, 11, 0.05)' : 'var(--bg-card)',
            transition: 'all 0.14s ease',
          }}
        >
          <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', marginBottom: '8px' }}>
            <div style={{ display: 'flex', alignItems: 'center', gap: '8px' }}>
              <ShieldAlert size={16} color="var(--accent-warning)" />
              <span style={{ fontSize: '13.5px', fontWeight: 700, color: 'var(--text-primary)' }}>
                Backup Mode
              </span>
            </div>
            <button className="btn btn-secondary btn-sm" type="button" aria-pressed={routingMode === 'backup'} disabled={disabled || !canUseBackup || routingMode === 'backup'} onClick={() => handleSwitchRoutingMode('backup')}>
              {routingMode === 'backup' ? 'Selected' : canUseBackup ? 'Use Backup' : 'Requires NetPilot engine'}
            </button>
          </div>
          <p style={{ fontSize: '11.5px', color: 'var(--text-secondary)', lineHeight: 1.5, marginBottom: '10px' }}>
            Prefer the primary adapter. If it fails, use the secondary adapter, then another healthy link. App rules can override this order.
          </p>

          {routingMode === 'backup' ? (
            <div
              onClick={e => e.stopPropagation()}
              style={{ display: 'grid', gridTemplateColumns: '1fr 1fr', gap: '8px', paddingTop: '6px', borderTop: '1px solid var(--border-color)' }}
            >
              <div>
                <label style={{ fontSize: '10.5px', color: 'var(--text-secondary)', display: 'block', marginBottom: '3px' }}>
                  Primary Adapter {osDefaultName ? `(OS default: ${osDefaultName})` : ''}
                </label>
                <select
                  aria-label="Primary Adapter"
                  value={config?.primaryAdapter || ''}
                  disabled={disabled}
                  onChange={e => handleSwitchRoutingMode('backup', e.target.value, config?.secondaryAdapter)}
                  style={{ width: '100%', padding: '4px 8px', fontSize: '11.5px' }}
                >
                  <option value="">Automatic</option>
                  {adapterNames.map(name => <option key={name} value={name} disabled={!names.includes(name) || name === config?.secondaryAdapter}>{label(name)}</option>)}
                </select>
              </div>
              <div>
                <label style={{ fontSize: '10.5px', color: 'var(--text-secondary)', display: 'block', marginBottom: '3px' }}>
                  Secondary / Backup Adapter
                </label>
                <select
                  aria-label="Secondary / Backup Adapter"
                  value={config?.secondaryAdapter || ''}
                  disabled={disabled}
                  onChange={e => handleSwitchRoutingMode('backup', config?.primaryAdapter || '', e.target.value)}
                  style={{ width: '100%', padding: '4px 8px', fontSize: '11.5px' }}
                >
                  <option value="">Automatic</option>
                  {adapterNames.map(name => <option key={name} value={name} disabled={!names.includes(name) || name === config?.primaryAdapter}>{label(name)}</option>)}
                </select>
              </div>
              <div style={{ gridColumn: '1 / -1', fontSize: '10px', color: 'var(--text-muted)' }}>
                Automatic uses an eligible healthy link.
                {config?.primaryAdapter && config.secondaryAdapter && <button type="button" className="btn btn-secondary btn-sm" disabled={disabled}
                  onClick={() => handleSwitchRoutingMode('backup', config.secondaryAdapter, config.primaryAdapter)}>Swap adapters</button>}
              </div>
            </div>
          ) : (
            <div
              onClick={e => e.stopPropagation()}
              style={{ paddingTop: '8px', borderTop: '1px solid var(--border-color)', fontSize: '10.5px', color: 'var(--text-muted)' }}
            >
              Choose Backup to set the primary and secondary adapters.
            </div>
          )}
        </div>
      </div>

      {/* Live Adapter Slots & Bandwidth Limiter Table */}
      <div className="card" style={{ marginBottom: 0 }}>
        <div className="card-title">
          <div style={{ display: 'flex', alignItems: 'center', gap: '8px' }}>
            <Sliders size={14} color="var(--accent-primary)" />
            <span>Connection health & speed caps</span>
          </div>
          <button className="btn btn-secondary btn-sm" onClick={() => void refresh()}>
            <RefreshCw size={12} />
            <span>Refresh</span>
          </button>
        </div>

        {status?.nics && status.nics.length > 0 ? (
          <div className="merge-table"><table className="data-table">
            <thead>
              <tr>
                <th>Adapter</th>
                <th>Probe State (v4 / v6)</th>
                <th>Weight (v4 / v6)</th>
                <th>Flows (Active / Total)</th>
                <th>Relayed / Link Speed</th>
                <th>Speed Cap (Mbit/s)</th>
              </tr>
            </thead>
            <tbody>
              {status.nics.map(slot => {
                const viaMbps = (((slot.RateIn || 0) + (slot.RateOut || 0)) * 8) / 1e6;
                const linkDownMbps = ((slot.LinkIn || 0) * 8) / 1e6;
                const linkUpMbps = ((slot.LinkOut || 0) * 8) / 1e6;
                const health = uplinkHealth(slot, status.config.ipv6Mode);
                return (
                  <tr key={slot.Name}>
                    <td>
                      <div style={{ display: 'flex', alignItems: 'center', gap: '8px', fontWeight: 600 }}>
                        <span className={`beszel-dot ${health === 'Online' ? 'online' : health === 'Checking' ? 'standby' : 'down'}`} title={health} />
                        <span>{label(slot.Name)}</span>
                      </div>
                    </td>
                    <td>
                      <div className="merge-probes">
                        <ProbeState family="v4" state={slot.State} />
                        <ProbeState family="v6" state={status.config.ipv6Mode === 'off' ? 'off' : slot.State6} />
                      </div>
                    </td>
                    <td className="font-mono" style={{ fontSize: '11.5px' }}>
                      {slot.Weight ? slot.Weight.toFixed(2) : '—'} / {slot.Weight6 ? slot.Weight6.toFixed(2) : '—'}
                    </td>
                    <td className="font-mono" style={{ fontSize: '11.5px' }}>
                      {slot.Active || 0} / {slot.Total || 0}
                      {slot.Failed > 0 && (
                        <span style={{ color: 'var(--text-danger)', marginLeft: '6px' }}>
                          ({slot.Failed} err)
                        </span>
                      )}
                    </td>
                    <td className="font-mono" style={{ fontSize: '11.5px' }}>
                      <div style={{ color: 'var(--accent-primary)', fontWeight: 600 }}>
                        Relayed · {formatProcessRate(viaMbps)}
                      </div>
                      <div className="merge-link-rates">
                        <span style={{ display: 'inline-flex', alignItems: 'center', gap: '2px' }}>
                          <ArrowDown size={10} color="var(--text-info)" /> {formatProcessRate(linkDownMbps)}
                        </span>
                        <span style={{ display: 'inline-flex', alignItems: 'center', gap: '2px' }}>
                          <ArrowUp size={10} color="var(--accent-warning)" /> {formatProcessRate(linkUpMbps)}
                        </span>
                      </div>
                    </td>
                    <td>
                      <div style={{ display: 'flex', alignItems: 'center', gap: '6px' }}>
                        <input
                          type="number"
                          placeholder="Unlimited"
                          min={0} max={1_000_000} step="any"
                          aria-label={`Speed cap for ${slot.Name}`}
                          disabled={liveDisabled}
                          value={limitInputs[slot.Name] ?? status?.limits?.[slot.Name] ?? ''}
                          onChange={e =>
                            setLimitInputs(prev => ({ ...prev, [slot.Name]: e.target.value }))
                          }
                          style={{ width: '90px', padding: '4px 7px', fontSize: '11.5px' }}
                        />
                        <button
                          className="btn btn-secondary btn-sm"
                          aria-label={`Apply speed cap for ${slot.Name}`}
                          disabled={liveDisabled || limitInputs[slot.Name] == null}
                          onClick={() => handleApplyLimit(slot.Name)}
                        >
                          Apply
                        </button>
                      </div>
                    </td>
                  </tr>
                );
              })}
            </tbody>
          </table></div>
        ) : (
          <div style={{ padding: '18px', color: 'var(--text-secondary)', fontSize: '12px', textAlign: 'center' }}>
            {status ? 'No eligible adapters detected. Connect an adapter and refresh.' : 'Discovering network adapters…'}
          </div>
        )}
      </div>

      <AdapterQuota status={status} active={active} />

      {/* Bottom 2-Column Grid: SOCKS5 Proxy & Engine Parameters */}
      <div className="grid-2">
        {/* Per-App SOCKS5 Proxy Balancer */}
        <div className="card" style={{ marginBottom: 0 }}>
          <div className="card-title">
            <div style={{ display: 'flex', alignItems: 'center', gap: '8px' }}>
              <Server size={14} color="var(--text-info)" />
              <span>SOCKS5 Multi-Link Proxy (No Admin Required)</span>
            </div>
            <span className={`status-pill ${status?.socksRunning ? 'pass' : 'blocked'}`}>
              {status?.socksRunning ? 'LISTENING' : 'STOPPED'}
            </span>
          </div>

          <p style={{ fontSize: '11.5px', color: 'var(--text-secondary)', marginBottom: '12px' }}>
            {canUseBackup ? 'Point individual apps at this local proxy to use NetPilot routing. Use 127.0.0.1:0 to choose a free port automatically.'
              : 'Select the NetPilot engine in Settings to use the local SOCKS5 proxy.'}
          </p>

          <div style={{ display: 'flex', gap: '8px', alignItems: 'center' }}>
            <input
              type="text"
              value={socksAddr}
              onChange={e => setSocksDraft(e.target.value)}
              aria-label="SOCKS5 listen address"
              disabled={liveDisabled || status?.socksRunning || !canUseBackup}
              placeholder="127.0.0.1:1080"
              style={{ flex: 1 }}
            />
            <button
              className={`btn ${status?.socksRunning ? 'btn-danger' : 'btn-primary'}`}
              onClick={() => void run('proxy', async () => {
                await api.controlNetMergeSocks(status?.socksRunning ? 'stop' : 'start', socksAddr);
                setSocksDraft(null);
              }, next => next.socksRunning ? `SOCKS5 listening on ${next.socksAddress}.` : 'SOCKS5 stopped.')}
              disabled={liveDisabled || (!status?.socksRunning && !canUseBackup)}
            >
              {status?.socksRunning ? 'Stop SOCKS5' : 'Start SOCKS5'}
            </button>
          </div>
        </div>

        {/* Engine Parameters & Crash Recovery */}
        <div className="card" style={{ marginBottom: 0 }}>
          <div className="card-title">
            <div style={{ display: 'flex', alignItems: 'center', gap: '8px' }}>
              <Sliders size={14} color="var(--accent-warning)" />
              <span>TUN & Scheduler Parameters</span>
            </div>
            <button className="btn btn-danger btn-sm" onClick={() => setConfirmCleanup(true)} disabled={liveDisabled || isRunning || confirmCleanup}>
              <ShieldAlert size={12} />
              <span>Emergency Route Cleanup</span>
            </button>
          </div>

          {confirmCleanup && <div role="alert" className="merge-state">
            <span>Remove leftover Net-Merge routes and tunnel interfaces?</span>
            <button type="button" className="btn btn-danger btn-sm" disabled={liveDisabled || isRunning} onClick={() => {
              setConfirmCleanup(false);
              void run('cleanup', () => api.cleanupNetMerge(), () => 'Route cleanup completed.');
            }}>Clean up routes</button>
            <button type="button" className="btn btn-secondary btn-sm" onClick={() => setConfirmCleanup(false)}>Cancel</button>
          </div>}

          {config && (
            <div style={{ display: 'flex', flexDirection: 'column', gap: '10px' }}>
              <div className="grid-2" style={{ gap: '8px' }}>
                <div>
                  <label style={{ fontSize: '11px', color: 'var(--text-secondary)', display: 'block', marginBottom: '3px' }}>
                    IPv6 Balancing Policy
                  </label>
                  <select
                    aria-label="IPv6 Balancing Policy" disabled={disabled}
                    value={config.ipv6Mode}
                    onChange={e => change('ipv6Mode', e.target.value)}
                    style={{ width: '100%' }}
                  >
                    <option value="auto">Auto (Only if all NICs support IPv6)</option>
                    <option value="on">Always On</option>
                    <option value="off">Disabled (IPv4 Only)</option>
                  </select>
                </div>

                <div>
                  <label style={{ fontSize: '11px', color: 'var(--text-secondary)', display: 'block', marginBottom: '3px' }}>
                    Virtual Adapter MTU
                  </label>
                  <input
                    type="number"
                    aria-label="Virtual Adapter MTU"
                    disabled={disabled}
                    value={config.mtu || ''}
                    min={1280}
                    max={65535}
                    onChange={e => change('mtu', Number(e.target.value))}
                    style={{ width: '100%' }}
                  />
                </div>
              </div>

              <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', paddingTop: '4px' }}>
                <label style={{ display: 'flex', alignItems: 'center', gap: '6px', fontSize: '11.5px', cursor: 'pointer', color: 'var(--text-strong)' }}>
                  <input
                    type="checkbox"
                    disabled={disabled || Object.keys(config.weights ?? {}).length > 0}
                    checked={config.autoWeight && Object.keys(config.weights ?? {}).length === 0}
                    onChange={e => change('autoWeight', e.target.checked)}
                  />
                  <span>Auto-Weight by Observed Throughput</span>
                </label>

                <button className="btn btn-primary btn-sm" disabled={disabled || changed || !Object.keys(configDraft).length} onClick={handleSaveConfig}>
                  Save Parameters
                </button>
              </div>
              {changed && <p role="alert" className="mobile-warning">These settings changed elsewhere. Discard the draft to see the saved values before editing.</p>}
              {!!Object.keys(configDraft).length && <button type="button" className="btn btn-secondary btn-sm" disabled={disabled} onClick={discard}>Discard parameter edits</button>}
              {!!Object.keys(config.weights ?? {}).length && <p className="rule-editor-note">Manual adapter weights take precedence over automatic weighting.</p>}
            </div>
          )}
        </div>
      </div>
    </div>
  );
};
