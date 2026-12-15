import { useEffect, useRef, useState, type ReactNode } from 'react';
import {
  api, type ConnectionProfile, type HotspotStatus,
  type MobileTunnelSettings, type InternetCheck,
} from '../api/wails';
import type { LiveViewProps } from '../api/telemetry';
import { SpeedTest } from '../components/SpeedTest';
import { TTLView } from './TTLView';
import { RefreshCw, RotateCcw, Save, Smartphone, Trash2 } from 'lucide-react';

const ipv6Label = (value: string) => value === 'off' ? 'IPv4 only' : value === 'on' ? 'IPv6 enabled' : 'Automatic';
const schedulingLabel = (value: string) => value === 'low-latency' ? 'Prefer lower latency' : 'Balanced';

const checks: Record<InternetCheck, string> = {
  '': 'TCP probes · Default or custom',
  'microsoft-apple': 'Microsoft and Apple',
  alidns: 'AliDNS',
  network: 'Each adapter’s DNS servers',
  custom: 'Custom DNS servers',
};

type MobileDraft = {
  check: InternetCheck;
  dns: string;
  mtu: string;
  ipv6Mode: string;
  scheduling: MobileTunnelSettings['scheduling'];
  probe4: string;
  probe6: string;
  adapter: string;
  autoApply: boolean;
  profile: string;
};

function makeDraft(value: Pick<MobileTunnelSettings, 'mtu' | 'ipv6Mode'> & Partial<MobileTunnelSettings>, adapter = '', autoApply = false, profile = ''): MobileDraft {
  return {
    check: value.internetCheck ?? '',
    dns: (value.checkDns ?? []).join(', '),
    mtu: String(value.mtu),
    ipv6Mode: value.ipv6Mode,
    scheduling: value.scheduling || 'balanced',
    probe4: (value.probeTargetsV4 ?? []).join(', '),
    probe6: (value.probeTargetsV6 ?? []).join(', '),
    adapter,
    autoApply,
    profile,
  };
}

function tunnelSettings(draft: MobileDraft): MobileTunnelSettings {
  const targets = (value: string) => value.split(/[\s,]+/).filter(Boolean);
  return {
    internetCheck: draft.check,
    checkDns: draft.check === 'custom' ? targets(draft.dns) : [],
    mtu: Number(draft.mtu),
    ipv6Mode: draft.ipv6Mode,
    scheduling: draft.scheduling,
    probeTargetsV4: targets(draft.probe4),
    probeTargetsV6: targets(draft.probe6),
  };
}

function SettingRow({ label, current, description, children }: { label: string; current: string; description: string; children: ReactNode }) {
  return <div className="mobile-setting-row">
    <div><strong>{label}</strong><span className="mobile-setting-current">{current}</span><p>{description}</p></div>
    <div className="mobile-setting-input">{children}</div>
  </div>;
}

export function ConnectivityView({ active, telemetry, initialTTL = false }: LiveViewProps & { initialTTL?: boolean }) {
  const [ttlVisited, setTTLVisited] = useState(initialTTL);
  const [hotspot, setHotspot] = useState<HotspotStatus | null>(null);
  const { status, interfaces } = telemetry;
  const [profiles, setProfiles] = useState<ConnectionProfile[]>([]);
  const [draft, setDraft] = useState<{ base: MobileDraft; values: MobileDraft; name: string } | null>(null);
  const [profileId, setProfileId] = useState('');
  const [confirmDelete, setConfirmDelete] = useState(false);
  const [profileError, setProfileError] = useState('');
  const [hotspotError, setHotspotError] = useState('');
  const loadError = hotspotError || telemetry.error;
  const [feedbackArea, setFeedbackArea] = useState<'mobile' | 'profiles'>('mobile');
  const settingsRef = useRef<HTMLElement>(null);
  const [profileName, setProfileName] = useState('');
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState('');
  const [notice, setNotice] = useState('');
  const request = useRef(0);

  const load = async () => {
    const version = ++request.current;
    const [hs, ps] = await Promise.allSettled([api.getHotspotStatus(), api.getProfiles()]);
    if (version !== request.current) return;
    if (hs.status === 'fulfilled') setHotspot(hs.value);
    if (ps.status === 'fulfilled') setProfiles(ps.value);
    setHotspotError(hs.status === 'rejected' ? String(hs.reason) : '');
    setProfileError(ps.status === 'rejected' ? String(ps.reason) : '');
  };

  const refresh = async () => { await Promise.all([load(), telemetry.refresh()]); };

  useEffect(() => {
    if (!active) return;
    void load();
    const timer = setInterval(load, 5000);
    return () => { request.current++; clearInterval(timer); };
  }, [active]);

  const config = status?.config;
  const applied = telemetry.data?.hotspot ?? hotspot?.status;
  const saved = config && applied ? makeDraft(config, applied.adapters?.[0], applied.autoApply, applied.profile) : null;
  const desired = draft?.values ?? saved;
  const stale = !!draft && JSON.stringify(draft.base) !== JSON.stringify(saved);
  const selected = profiles.find(profile => profile.id === profileId);
  const preview = selected?.netMerge;
  const preset = hotspot?.profiles.find(p => p.id === selected?.hotspotProfile);
  const present = new Set(status?.nics?.filter(nic => nic.Present).map(nic => nic.Name));
  const connected = interfaces.filter(link => link.isUp && link.ip && (!link.isVirtual || present.has(link.name)));
  const candidates = connected.filter(link => hotspot?.adapters.includes(link.name));
  const selectedConnected = !desired?.adapter || connected.some(link => link.name === desired.adapter);
  const defaultLink = connected.find(link => link.isDefault);
  const linkLabel = (name: string) => connected.find(link => link.name === name)?.displayName || name;
  const mtu = Number(desired?.mtu);
  const customServers = desired?.check === 'custom' ? tunnelSettings(desired).checkDns : undefined;
  const validDNS = !customServers || (customServers.length > 0 && customServers.length <= 4);
  const valid = validDNS && Number.isInteger(mtu) && mtu >= 1280 && mtu <= 65535 && selectedConnected;

  const loadDraft = (values: MobileDraft, name = '') => {
    if (!saved) return;
    setDraft({ base: draft?.base ?? saved, values, name });
    setNotice('');
    setError('');
  };
  const edit = <K extends keyof MobileDraft,>(key: K, value: MobileDraft[K]) => {
    if (desired) loadDraft({ ...desired, [key]: value }, draft?.name);
  };
  const clearDraft = () => { setDraft(null); setError(''); setNotice(''); };
  const feedback = error ? <p className="mobile-message mobile-error" role="alert">{error}</p>
    : notice ? <p className="mobile-message" role="status">{notice}</p> : null;
  const change = async (operation: () => Promise<string>, area: 'mobile' | 'profiles' = 'mobile') => {
    setFeedbackArea(area);
    setBusy(true);
    setError('');
    setNotice('');
    try {
      setNotice(await operation());
      await refresh();
    } catch (err) {
      setError(err instanceof Error ? err.message : String(err));
      await refresh();
    } finally {
      setBusy(false);
    }
  };

  return <div className="mobile-page">
    <header className="mobile-page-header">
      <div>
        <h1><Smartphone size={16} color="var(--accent-primary)" /> Mobile &amp; Connectivity</h1>
        <p>Identify the PC link connected to your phone and tune how the NetPilot tunnel handles that connection.</p>
      </div>
      <button className="btn btn-secondary btn-sm" type="button" disabled={busy} onClick={() => { setError(''); void refresh(); }}>
        <RefreshCw size={12} /> Refresh
      </button>
    </header>

    {hotspotError && <p className="mobile-message mobile-error" role="alert">{hotspotError}</p>}

    <section ref={settingsRef} className="card mobile-settings" aria-labelledby="mobile-settings-heading">
      <div className="card-title">
        <span id="mobile-settings-heading">Hotspot &amp; tunnel settings</span>
        <span className="rule-editor-note">{status?.isRunning ? `Connected · ${status.routingMode === 'backup' ? 'Backup' : 'Speed'}` : 'Tunnel in standby'}
          {defaultLink && ` · OS link ${linkLabel(defaultLink.name)}`}</span>
      </div>
      {config && hotspot && saved && desired ? <>
        <div className="mobile-profile-picker">
          <strong>Suggested profiles</strong>
          <p>Load a starting point into Desired values, then customize and apply when ready.</p>
          <div className="mobile-actions">
            {hotspot.profiles.map(profile => <button key={profile.id} type="button" className="btn btn-secondary btn-sm"
              disabled={busy} title={profile.description} onClick={() => {
                loadDraft({ ...desired, profile: profile.id, mtu: String(profile.mtu), ipv6Mode: profile.ipv6Mode }, profile.name);
              }}>{profile.name}</button>)}
          </div>
          {draft?.name && <p role="status">Loaded into draft · {draft.name}</p>}
        </div>

        <form onSubmit={event => { event.preventDefault(); if (!draft || !valid || busy || stale || loadError) return; void change(async () => {
          const result = await api.saveMobileSettings({
            ...tunnelSettings(desired), expected: tunnelSettings(draft.base), adapter: desired.adapter, autoApply: desired.autoApply, profile: desired.profile,
          });
          clearDraft();
          return result.note || 'Mobile settings saved.';
        }); }}>
          <fieldset disabled={busy} className="mobile-settings-fields">
            <div className="mobile-settings-labels"><h3>Current settings</h3><h3>Desired values</h3></div>
            <SettingRow label="Phone hotspot adapter" current={saved.adapter ? linkLabel(saved.adapter) : 'No adapter saved'}
              description="Pick the PC’s Wi-Fi adapter for a wireless hotspot, or the USB adapter for tethering. The selected adapter is recorded with the Mobile settings.">
              <select aria-label="Phone hotspot adapter" value={desired.adapter} onChange={event => edit('adapter', event.target.value)}>
                <option value="">No hotspot adapter selected</option>
                {!selectedConnected && <option value={desired.adapter} disabled>{desired.adapter} · disconnected</option>}
                {connected.map(link => <option key={link.name} value={link.name}>
                  {link.displayName || link.name}{candidates.includes(link) ? ' · likely phone or cellular' : link.isDefault ? ' · current internet link' : ''}
                </option>)}
              </select>
              {candidates.length === 1 && <button type="button" className="btn btn-secondary btn-sm" onClick={() => edit('adapter', candidates[0].name)}>
                Use detected adapter · {linkLabel(candidates[0].name)}
              </button>}
              {candidates.length !== 1 && defaultLink && <button type="button" className="btn btn-secondary btn-sm" onClick={() => edit('adapter', defaultLink.name)}>
                Use current connection · {linkLabel(defaultLink.name)}
              </button>}
            </SettingRow>
            <SettingRow label="Tunnel MTU" current={`${config.mtu} bytes saved${status?.runningMtu ? ` · ${status.runningMtu} running` : ''}`}
              description="Maximum packet size inside the virtual tunnel. Start with defaults on a stable link. Try 1420 if sites stall over a hotspot.">
              <input aria-label="Tunnel MTU" type="number" min={1280} max={65535} step={1} value={desired.mtu}
                onChange={event => edit('mtu', event.target.value)} />
            </SettingRow>
            <SettingRow label="Tunnel IPv6" current={ipv6Label(saved.ipv6Mode)}
              description="Automatic lets the engine use IPv6 when all eligible links support it. Enable it for capable links, or choose IPv4 only to troubleshoot IPv6 connectivity.">
              <select aria-label="Tunnel IPv6" value={desired.ipv6Mode} onChange={event => edit('ipv6Mode', event.target.value)}>
                <option value="auto">Automatic</option><option value="on">Enable IPv6</option><option value="off">IPv4 only</option>
              </select>
            </SettingRow>
            <SettingRow label="Speed-mode scheduling" current={schedulingLabel(saved.scheduling)}
              description="Balanced spreads new flows across links. Lower latency gives faster-responding links more preference. Backup mode follows its adapter order.">
              <select aria-label="Speed-mode scheduling" value={desired.scheduling} onChange={event => edit('scheduling', event.target.value === 'low-latency' ? 'low-latency' : 'balanced')}>
                <option value="balanced">Balanced</option><option value="low-latency">Prefer lower latency</option>
              </select>
            </SettingRow>
            <SettingRow label="Internet check" current={checks[saved.check]}
              description="Use another check when web pages work but an adapter shows no internet. DNS checks send a lookup on each link and leave app DNS settings unchanged.">
              <select aria-label="Internet check" value={desired.check} onChange={event => edit('check', event.target.value as InternetCheck)}>
                {Object.entries(checks).map(([key, name]) => <option value={key} key={key}>{name}</option>)}
              </select>
              {desired.check === 'custom' && <>
                <input aria-label="DNS servers for internet check" value={desired.dns} onChange={event => edit('dns', event.target.value)}
                  placeholder="1.1.1.1, [2606:4700:4700::1111]:53" />
                <small className={validDNS ? 'rule-editor-note' : 'mobile-warning'}>Enter one to four DNS server IPs. Port 53 is the default.</small>
              </>}
              {desired.check && <small className="rule-editor-note">Saved TCP targets are used when the selected check has no server for an address family.</small>}
              {saved.check === 'custom' && <small className="rule-editor-note">Saved servers · {saved.dns}</small>}
            </SettingRow>
            <SettingRow label="IPv4 reachability probes" current={saved.probe4 || 'Engine defaults'}
              description="TCP checks accept a hostname or IPv4 address with an optional port. Separate targets with commas or spaces. Leave blank for Cloudflare and Google.">
              <input aria-label="IPv4 reachability probes" value={desired.probe4} placeholder="Engine defaults"
                onChange={event => edit('probe4', event.target.value)} />
            </SettingRow>
            <SettingRow label="IPv6 reachability probes" current={saved.probe6 || 'Engine defaults'}
              description="Checks IPv6 link health. Bracket an IPv6 address when adding a port, for example [2606:4700:4700::1111]:443.">
              <input aria-label="IPv6 reachability probes" value={desired.probe6} placeholder="Engine defaults"
                onChange={event => edit('probe6', event.target.value)} />
            </SettingRow>
            <SettingRow label="Auto-apply saved hotspot preset" current={saved.autoApply ? 'On' : 'Off'}
              description="With no active Mobile configuration, detection of USB tethering or cellular can apply the last built-in preset in Live Mode.">
              <label className="mobile-check"><input type="checkbox" checked={desired.autoApply}
                onChange={event => edit('autoApply', event.target.checked)} /> Enable auto-apply</label>
            </SettingRow>
            {stale && draft && <div className="mobile-warning" role="alert">
              Settings changed while you were editing. Compare both columns before replacing the current values.
              <button type="button" className="btn btn-secondary btn-sm" onClick={() => setDraft({ ...draft, base: saved })}>Keep my draft</button>
            </div>}
            {!selectedConnected && <p className="mobile-warning">The saved adapter is disconnected. Select a connected adapter or clear the selection.</p>}
            {desired.autoApply && (applied?.enabled || desired.adapter || draft && JSON.stringify(tunnelSettings(desired)) !== JSON.stringify(tunnelSettings(saved))) &&
              <p className="mobile-warning">Auto-apply pauses while Mobile settings are active. Restore previous settings before enabling it on its own.</p>}
            <div className="mobile-actions mobile-settings-actions">
              <button className="btn btn-emerald btn-sm" type="submit" disabled={!draft || !valid || stale || !!loadError}><Save size={13} /> Apply changes</button>
              <button className="btn btn-secondary btn-sm" type="button" disabled={!draft} onClick={clearDraft}>Discard edits</button>
              <button className="btn btn-secondary btn-sm" type="button" onClick={() => {
                loadDraft(makeDraft(hotspot.defaults, desired.adapter, false, 'hotspot-bypass'), 'Tunnel defaults');
              }}>Load defaults</button>
              <button className="btn btn-secondary btn-sm" type="button" disabled={!applied?.enabled || !!draft || !!loadError}
                onClick={() => void change(async () => { const result = await api.revertHotspot(); clearDraft(); return result.note || 'Previous settings restored.'; })}>
                <RotateCcw size={12} /> Restore previous
              </button>
            </div>
          </fieldset>
        </form>
        {feedbackArea === 'mobile' && feedback}
        {status?.modeChangePending && !status.restartForMode && <p role="status">Waiting for the tunnel to confirm the new mode…</p>}
        {!!status?.runningMtu && status.runningMtu !== config.mtu && <p className="mobile-warning">Restart the tunnel to use the saved MTU.</p>}
        {config.engineSource && config.engineSource !== 'builtin' && !status?.restartForMode && <p className="mobile-warning">Select the NetPilot engine in Settings to use scheduling and custom internet checks.</p>}
        {status?.restartForMode && <p className="mobile-warning">A separate engine is running. Restart it from NetPilot to pick up saved tunnel settings. Probe and scheduling controls require the NetPilot engine.</p>}
        <details className="mobile-help">
          <summary>Limitations and suggestions</summary>
          <ul>
            <li>USB sharing drivers and cellular interfaces can be suggested automatically. A PC Wi-Fi adapter can join any access point, so select it manually when your phone shares over Wi-Fi.</li>
            <li>MTU and IPv6 apply to the whole NetPilot tunnel. The adapter selector records which link you use. Use Rules to pin individual apps.</li>
            <li>Mobile and Net-Merge share tunnel settings. Restore previous returns to the values from before the first Mobile change and turns off auto-apply. Load defaults only changes the draft.</li>
            <li>Try one setting at a time. If a smaller MTU or IPv4-only mode helps, compare connectivity before changing the other values. Link benchmarks use data on the selected connection.</li>
          </ul>
        </details>
      </> : <p className="rule-editor-note" role="status">Reading saved Mobile settings…</p>}
    </section>

    {config && desired && <details className="card mobile-details">
      <summary>Connection profiles</summary>
      {profileError && <p className="mobile-message mobile-error" role="alert">{profileError}</p>}
      <p className="rule-editor-note">Save the desired tunnel values together with the current routing mode, adapter order and automatic weighting.</p>
      <form className="mobile-save-profile" onSubmit={event => {
        event.preventDefault();
        if (!valid || !profileName.trim() || busy || loadError || profileError) return;
        void change(async () => {
          const created = await api.saveProfile({ id: '', name: profileName.trim(), netMerge: { ...config, ...tunnelSettings(desired) } });
          setProfileId(created.id);
          setConfirmDelete(false);
          setProfileName('');
          return 'Profile saved. Your current settings are unchanged.';
        }, 'profiles');
      }}>
        <label>Save desired values as a profile<input value={profileName} disabled={busy} maxLength={120} onChange={event => setProfileName(event.target.value)} placeholder="Profile name" /></label>
        <button type="submit" className="btn btn-secondary btn-sm" disabled={busy || !valid || !!loadError || !!profileError || !profileName.trim()}><Save size={12} /> Save profile</button>
      </form>
      <div className="mobile-saved-profiles">
        <label>Review a profile
          <select value={profileId} disabled={busy} onChange={event => {
            setProfileId(event.target.value);
            setConfirmDelete(false);
            setNotice('');
            setError('');
          }}>
            <option value="">Choose a profile…</option>
            {profiles.map(profile => <option key={profile.id} value={profile.id}>{profile.name}{profile.builtin && ' · built-in'}</option>)}
          </select>
        </label>
        {preview && selected && !profileError && <>
          {selected.description && <p>{selected.description}</p>}
          <div className="profile-preview">
            <span>{preview.routingMode === 'backup' ? 'Backup' : 'Speed'} · {schedulingLabel(preview.scheduling || '')} · Automatic weighting {preview.autoWeight ? 'on' : 'off'}</span>
            <span>Primary · {preview.primaryAdapter ? linkLabel(preview.primaryAdapter) : 'Automatic'} · Backup · {preview.secondaryAdapter ? linkLabel(preview.secondaryAdapter) : 'Automatic'}</span>
            <span>MTU {preset?.mtu || preview.mtu} · IPv6 · {ipv6Label(preset?.ipv6Mode || preview.ipv6Mode)}</span>
            <span>Internet check · {checks[preview.internetCheck || '']}{preview.checkDns?.length ? ` · ${preview.checkDns.join(', ')}` : ''}</span>
            <span>IPv4 probes · {preview.probeTargetsV4?.join(', ') || 'Engine defaults'} · IPv6 probes · {preview.probeTargetsV6?.join(', ') || 'Engine defaults'}</span>
            {preset && <span>Requires a connected mobile adapter for {preset.name}.</span>}
          </div>
          {draft && <p className="mobile-warning">Apply or discard your Mobile edits before applying a full profile.</p>}
          {confirmDelete && !selected.builtin ?
            <div className="mobile-actions">
              <strong>Delete {selected.name}?</strong>
              <button type="button" className="btn btn-danger btn-sm" disabled={busy} onClick={() => void change(async () => {
                await api.deleteProfile(selected.id);
                setProfileId('');
                setConfirmDelete(false);
                return 'Profile deleted.';
              }, 'profiles')}>Delete profile</button>
              <button type="button" className="btn btn-secondary btn-sm" disabled={busy} onClick={() => setConfirmDelete(false)}>Cancel</button>
            </div> :
            <div className="mobile-actions">
              <button type="button" className="btn btn-secondary btn-sm" disabled={busy || !!loadError} onClick={() => {
                loadDraft(makeDraft({ ...preview, mtu: preset?.mtu || preview.mtu, ipv6Mode: preset?.ipv6Mode || preview.ipv6Mode },
                  desired.adapter, desired.autoApply, preset?.id || desired.profile), selected.name);
                settingsRef.current?.scrollIntoView({ block: 'start' });
              }}>Load Mobile values into draft</button>
              <button type="button" disabled={busy || !!draft || !!loadError} className="btn btn-emerald btn-sm" onClick={() => void change(async () => {
                await api.applyProfile(selected.id);
                return `${selected.name} applied. Changes to the MTU take effect on the next tunnel start.`;
              }, 'profiles')}>Apply connection profile</button>
              {!selected.builtin && <button type="button" className="btn btn-danger btn-sm" disabled={busy} onClick={() => setConfirmDelete(true)}>
                <Trash2 size={12} /> Delete
              </button>}
            </div>}
        </>}
      </div>
      {feedbackArea === 'profiles' && feedback}
    </details>}

    <details className="card mobile-details mobile-ttl" open={initialTTL} onToggle={event => {
      if (event.currentTarget.open) setTTLVisited(true);
    }}>
      <summary>Advanced · Packet TTL &amp; Hop Limit</summary>
      <p className="rule-editor-note">These OS packet settings have separate preview, apply, and restore controls.</p>
      {ttlVisited && <TTLView />}
    </details>

    <SpeedTest links={connected.filter(link => present.has(link.name))} selected={desired?.adapter || ''} proxyReady={!!status?.socksRunning} />
  </div>;
}
