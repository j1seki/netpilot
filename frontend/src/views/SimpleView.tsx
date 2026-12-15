import { useEffect, useState } from 'react';
import { Activity, ArrowDown, ArrowRight, ArrowUp, Edit3, GitMerge, Pencil, Plus, Sliders } from 'lucide-react';
import { api, type RuleRecord } from '../api/wails';
import { Sparkline } from '../components/Charts';
import { NetMergeControl } from '../components/NetMergeControl';
import { RuleEditor, type RuleDraft } from '../components/RuleEditor';
import { ruleTitle } from '../components/RuleAction';
import { physicalLinks, uplinkHealth, type Telemetry } from '../api/telemetry';
import { SimpleTrafficChart } from '../components/SimpleTrafficChart';
import { formatProcessRate } from '../processes';
import type { MainTab } from '../App';
import './SimpleView.css';

export function SimpleView({ telemetry, openAdvanced }: {
  telemetry: Telemetry;
  openAdvanced: (tab: MainTab) => void;
}) {
  const { status, interfaces, history: samples, error: statusError, dryRun, refresh } = telemetry;
  const interfacesLoaded = !!telemetry.data;
  const [rules, setRules] = useState<RuleRecord[] | null>(null);
  const [rulesError, setRulesError] = useState('');
  const [draft, setDraft] = useState<RuleDraft | null>(null);
  const [pending, setPending] = useState(false);
  const [actionError, setActionError] = useState('');
  const running = status?.isRunning ?? false;
  const backup = (status?.routingMode ?? status?.config.routingMode) === 'backup';
  const slots = status?.nics ?? [];
  const present = new Map(slots.filter(slot => slot.Present).map(slot => [slot.Name, slot]));
  const links = physicalLinks(interfaces);
  const activeCount = slots.reduce((total, slot) => total + (slot.Active || 0), 0);
  const health = new Map(links.map(link => {
    const slot = present.get(link.name);
    return [link.name, !link.isUp ? 'Offline' : slot ? uplinkHealth(slot, status?.config.ipv6Mode)
      : link.ip ? 'Local connection' : 'Waiting for address'];
  }));
  const onlineCount = links.filter(link => health.get(link.name) === 'Online').length;
  const checking = links.some(link => health.get(link.name) === 'Checking');
  const latest = samples[samples.length - 1];
  const traffic = running ? latest?.routed : latest?.host;

  const refreshRules = async () => {
    try {
      setRules(await api.getRules());
      setRulesError('');
    } catch (error) {
      setRulesError(error instanceof Error ? error.message : String(error));
    }
  };

  useEffect(() => {
    void refreshRules();
  }, []);

  const toggleRouting = async () => {
    if (!status || pending || statusError || (dryRun && !running)) return;
    const next = !running;
    setPending(true);
    setActionError('');
    try {
      await api.toggleNetMerge(next);
      await refresh();
    } catch (error) {
      setActionError(error instanceof Error ? error.message : String(error));
    } finally {
      setPending(false);
    }
  };

  const summary = statusError || !status ? undefined
    : dryRun && !running ? 'Dry-Run is active. Enable Live Mode in Settings to start routing.'
    : running ? (backup ? `Backup · ${status.activeAdapter || 'Automatic'}` : `Speed · ${activeCount} active ${activeCount === 1 ? 'flow' : 'flows'}`)
    : status.socksRunning ? `SOCKS5 only · ${status.socksAddress}`
      : backup ? 'Backup · Switch to another connection if the primary link fails.'
        : 'Speed · Distribute new connections across healthy adapters.';
  const adapterName = (name: string) => {
    if (name === 'ALL' || name === 'net-merge') return 'NetPilot default';
    if (name === 'FASTEST') return 'Fastest adapter';
    return links.find(link => link.name === name)?.displayName || name;
  };

  return (
    <main className="app-content">
      <div className="simple-workspace">
        <div className="simple-routing simple-motion" aria-busy={pending}>
          <NetMergeControl
            running={running}
            busy={pending}
            disabled={!status || !!statusError || (dryRun && !running)}
            statusLabel={statusError ? 'Status unavailable' : !status ? 'Checking status…' : undefined}
            summary={summary}
            onToggle={() => void toggleRouting()}
            actions={<button type="button" className="btn btn-secondary" onClick={() => openAdvanced(dryRun && !running ? 'settings' : 'netmerge')}>
              <Sliders size={13} aria-hidden="true" />{dryRun && !running ? 'Open Settings' : 'Routing Settings'}
            </button>}
          />
        </div>
        {actionError && <p className="diagnostic-feedback diagnostic-error" role="alert">{actionError}</p>}

        <div className="simple-overview">
          <section className="card simple-table-card simple-adapters simple-motion" aria-labelledby="simple-adapters">
            <div className="card-title simple-card-heading">
              <h2 id="simple-adapters"><GitMerge size={15} aria-hidden="true" />Network Adapters{interfacesLoaded && ` (${links.length})`}</h2>
              {interfacesLoaded && <span className="rule-editor-note">{onlineCount} online</span>}
            </div>
            {links.length ? <div className="simple-table-scroll">
              <table className="data-table">
                <thead><tr><th scope="col">Adapter</th><th scope="col">Download</th><th scope="col">Upload</th><th scope="col">Trend</th></tr></thead>
                <tbody>{links.map(link => {
                  const slot = present.get(link.name);
                  const connection = health.get(link.name);
                  const dot = connection === 'Online' ? 'online' : connection === 'No internet' || connection === 'Offline' ? 'down' : 'standby';
                  const state = connection !== 'Online' ? connection
                    : !running && link.isDefault ? 'System Default'
                    : running && backup ? (slot?.Name === status?.activeUplink || slot?.Active ? 'In use' : 'Available')
                    : running ? 'Routing enabled' : 'Online';
                  return <tr key={link.name}>
                    <td>
                      <div className="simple-adapter-name">
                        <span className={`beszel-dot ${dot}`} aria-hidden="true" />
                        <strong title={link.name}>{link.displayName || link.name}</strong>
                      </div>
                      <span className="rule-editor-note">{state}{link.latencyWebMs > 0 && ` · ${Math.round(link.latencyWebMs)} ms`}</span>
                    </td>
                    <td className="font-mono simple-download">{formatProcessRate(link.rxMbps || 0)}</td>
                    <td className="font-mono simple-upload">{formatProcessRate(link.txMbps || 0)}</td>
                    <td><div aria-hidden="true"><Sparkline data={samples.map(sample => sample.adapters[link.name]?.rx || 0)}
                      width={72} height={18} color="var(--accent-primary)" /></div></td>
                  </tr>;
                })}</tbody>
              </table>
            </div> : !statusError && <p className="adapter-visibility-note">{interfacesLoaded ? 'No network adapters detected.' : 'Loading adapters…'}</p>}
            <div className="simple-adapter-footer">
              <span>{!interfacesLoaded ? 'Reading connections…' : checking ? 'Checking internet access…'
                : !onlineCount ? 'No adapter has passed the connection check.'
                : onlineCount === 1 ? 'Connect a second adapter to use both links together.'
                : `${onlineCount} adapters available for routing`}</span>
              <button type="button" className="simple-link" onClick={() => openAdvanced('dashboard')}>View systems <ArrowRight size={13} /></button>
            </div>
          </section>

          <section className="card simple-traffic simple-motion" aria-labelledby="simple-traffic">
            <div className="card-title simple-card-heading">
              <h2 id="simple-traffic"><Activity size={15} aria-hidden="true" />{statusError ? 'Last Observed Traffic' : running ? 'Forwarded Traffic' : 'Adapter Traffic'}</h2>
              <button type="button" className="simple-link" onClick={() => openAdvanced('usage')}>Metrics <ArrowRight size={13} /></button>
            </div>
            <div className="simple-traffic-rates">
              <div className="simple-traffic-rate">
                <span className="simple-rate-icon simple-download"><ArrowDown size={15} aria-hidden="true" /></span>
                <div><span>Download</span><strong className="font-mono">{formatProcessRate(traffic?.rx)}</strong></div>
              </div>
              <div className="simple-traffic-rate">
                <span className="simple-rate-icon simple-upload"><ArrowUp size={15} aria-hidden="true" /></span>
                <div><span>Upload</span><strong className="font-mono">{formatProcessRate(traffic?.tx)}</strong></div>
              </div>
            </div>
            <div className="simple-traffic-monitor">
              <SimpleTrafficChart samples={samples} routed={running} />
            </div>
          </section>
        </div>

        <section className="card simple-table-card simple-policies simple-motion" aria-labelledby="simple-policy-title">
          <div className="card-title simple-card-heading">
            <h2 id="simple-policy-title"><Edit3 size={14} aria-hidden="true" />Application Routing Policies{rules && ` (${rules.length})`}</h2>
            <div className="simple-policy-actions">
              <button type="button" className="simple-link" onClick={() => openAdvanced('rules')}>Manage rules <ArrowRight size={13} /></button>
              <button type="button" className="btn btn-primary btn-sm" onClick={() => setDraft({})}><Plus size={12} aria-hidden="true" />Add App</button>
            </div>
          </div>
          {!!rules?.length && <p className="adapter-visibility-note">{status?.systemAppRules ? 'Rules apply as apps open new connections.'
            : status?.socksRunning ? 'Rules apply to apps using the NetPilot proxy.'
              : running ? 'The running engine uses its own routing configuration.'
                : 'Saved rules apply when the NetPilot engine is routing.'}</p>}
          {rulesError && <p className="diagnostic-feedback diagnostic-error" role="alert">{rulesError} <button type="button" className="btn btn-secondary btn-sm" onClick={() => void refreshRules()}>Retry</button></p>}
          {rules?.length ? <div className="simple-table-scroll">
            <table className="data-table">
              <thead><tr><th scope="col">Application</th><th scope="col">Configured route</th><th scope="col">State</th><th scope="col">Actions</th></tr></thead>
              <tbody>{rules.map(rule => <tr key={rule.id}>
                <td><strong>{ruleTitle(rule)}</strong></td>
                <td><span className="simple-rule-route font-mono">{adapterName(rule.preferredInterface)}
                  {rule.fallbackInterface && <><ArrowRight size={12} aria-hidden="true" />{adapterName(rule.fallbackInterface)}</>}</span></td>
                <td><span className={`status-pill ${rule.enabled ? 'pass' : 'blocked'}`}>{rule.enabled ? 'Enabled' : 'Paused'}</span></td>
                <td><button type="button" className="btn btn-secondary btn-sm" aria-label={`Edit ${ruleTitle(rule)}`}
                  onClick={() => setDraft({ rule })}><Pencil size={12} aria-hidden="true" />Edit</button></td>
              </tr>)}</tbody>
            </table>
          </div> : rules !== null ? <div className="simple-empty-rules">
            <span className="simple-empty-icon"><GitMerge size={21} aria-hidden="true" /></span>
            <div><strong>All apps follow the default route</strong>
              <p>Use Add App to choose a preferred adapter and a backup for one application.</p>
            </div>
          </div> : !rulesError && <p className="adapter-visibility-note">Loading rules…</p>}
        </section>
      </div>
      {draft && <RuleEditor simple draft={draft} interfaces={links}
        close={() => setDraft(null)} saved={() => { setDraft(null); void refreshRules(); }} />}
    </main>
  );
}
