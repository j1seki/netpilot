import type { LiveViewProps } from '../api/telemetry';
import React, { useEffect, useState } from 'react';
import {
  api,
  DNSResult,
  PingResult,
  PortResult,
} from '../api/wails';
import {
  Activity,
  AlertCircle,
  CheckCircle2,
  Globe,
  Power,
  Radio,
  Save,
  Search,
  Server,
  Trash2,
  Wifi,
} from 'lucide-react';

const RECORD_TYPES = ['A', 'AAAA', 'CNAME', 'MX', 'NS', 'TXT', 'PTR', 'ALL'];
const PING_COUNTS = [1, 4, 8, 12, 20];

function elapsed(ms: number) {
  return ms < 0.1 ? '<0.1 ms' : `${ms.toFixed(1)} ms`;
}

function errorText(err: unknown): string {
  return err instanceof Error ? err.message : String(err);
}

export const Tools: React.FC<LiveViewProps> = ({ telemetry }) => {
  const { interfaces, refresh, dryRun, error: telemetryError } = telemetry;
  const [labelBusy, setLabelBusy] = useState('');
  const [labelDraft, setLabelDraft] = useState<Record<string, string>>({});
  const [errorMsg, setErrorMsg] = useState('');
  const [successMsg, setSuccessMsg] = useState('');

  const [pingHost, setPingHost] = useState('1.1.1.1');
  const [pingCount, setPingCount] = useState(4);
  const [pingTimeout, setPingTimeout] = useState(1000);
  const [pingResult, setPingResult] = useState<PingResult | null>(null);
  const [pingBusy, setPingBusy] = useState(false);

  const [dnsHost, setDnsHost] = useState('example.com');
  const [dnsType, setDnsType] = useState('A');
  const [dnsResult, setDnsResult] = useState<DNSResult | null>(null);
  const [dnsBusy, setDnsBusy] = useState(false);

  const [portHost, setPortHost] = useState('1.1.1.1');
  const [port, setPort] = useState('443');
  const [portTimeout, setPortTimeout] = useState(3000);
  const [portResult, setPortResult] = useState<PortResult | null>(null);
  const [portBusy, setPortBusy] = useState(false);

  const [wolMac, setWolMac] = useState('');
  const [wolBroadcast, setWolBroadcast] = useState('255.255.255.255');
  const [wolPort, setWolPort] = useState('9');
  const [wolBusy, setWolBusy] = useState(false);

  useEffect(() => {
    if (!successMsg) return;
    const timer = setTimeout(() => setSuccessMsg(''), 4000);
    return () => clearTimeout(timer);
  }, [successMsg]);

  const flash = (msg: string) => {
    setErrorMsg('');
    setSuccessMsg(msg);
  };

  const validPort = (value: string) => Number.isInteger(Number(value)) && Number(value) >= 1 && Number(value) <= 65535;
  const blockedWol = !!telemetryError || dryRun || wolBusy || !wolMac.trim() || !validPort(wolPort);

  const runPing = async () => {
    if (pingBusy || !pingHost.trim()) return;
    setErrorMsg('');
    setSuccessMsg('');
    setPingBusy(true);
    setPingResult(null);
    try {
      setPingResult(await api.pingHost(pingHost.trim(), pingCount, pingTimeout));
    } catch (err) {
      setErrorMsg(`Ping failed: ${errorText(err)}`);
    } finally {
      setPingBusy(false);
    }
  };

  const runDns = async () => {
    if (dnsBusy || !dnsHost.trim()) return;
    setErrorMsg('');
    setSuccessMsg('');
    setDnsBusy(true);
    setDnsResult(null);
    try {
      setDnsResult(await api.lookupDns(dnsHost.trim(), dnsType));
    } catch (err) {
      setErrorMsg(`DNS lookup failed: ${errorText(err)}`);
    } finally {
      setDnsBusy(false);
    }
  };

  const runPort = async () => {
    if (portBusy || !portHost.trim() || !validPort(port)) return;
    setErrorMsg('');
    setSuccessMsg('');
    setPortBusy(true);
    setPortResult(null);
    try {
      setPortResult(await api.checkTcpPort(portHost.trim(), Number(port), portTimeout));
    } catch (err) {
      setErrorMsg(`Port check failed: ${errorText(err)}`);
    } finally {
      setPortBusy(false);
    }
  };

  const runWol = async () => {
    if (blockedWol) return;
    setErrorMsg('');
    setSuccessMsg('');
    setWolBusy(true);
    try {
      await api.wakeOnLan(wolMac.trim(), wolBroadcast.trim(), Number(wolPort));
      flash(`Magic packet sent to ${wolMac.trim()}`);
    } catch (err) {
      setErrorMsg(`Wake-on-LAN failed: ${errorText(err)}`);
    } finally {
      setWolBusy(false);
    }
  };

  const saveLabel = async (name: string, clear = false) => {
    if (labelBusy || (!clear && labelDraft[name] == null)) return;
    setErrorMsg('');
    setSuccessMsg('');
    setLabelBusy(name);
    try {
      const value = clear ? '' : labelDraft[name].trim();
      if (value) await api.saveAdapterLabel(name, value);
      else await api.deleteAdapterLabel(name);
      await refresh();
      setLabelDraft(prev => {
        const next = { ...prev };
        delete next[name];
        return next;
      });
      flash(value ? `Renamed ${name} to "${value}"` : `Cleared friendly name for ${name}`);
    } catch (err) {
      setErrorMsg(`Could not save adapter name. ${errorText(err)}`);
    } finally {
      setLabelBusy('');
    }
  };

  const latencyColor = (ms: number) =>
    ms <= 0 ? 'var(--text-muted)' : ms < 50 ? 'var(--text-success)' : ms < 150 ? 'var(--text-warning)' : 'var(--text-danger)';

  return (
    <div className="tools-page">
      {errorMsg && (
        <div role="alert" style={{
          padding: '9px 12px',
          borderRadius: '7px',
          background: 'rgba(244, 63, 94, 0.12)',
          border: '1px solid rgba(244, 63, 94, 0.3)',
          color: 'var(--text-danger)',
          fontSize: '11.5px',
          display: 'flex',
          alignItems: 'center',
          gap: '7px',
        }}>
          <AlertCircle size={14} />
          <span>{errorMsg}</span>
        </div>
      )}

      {successMsg && (
        <div role="status" style={{
          padding: '9px 12px',
          borderRadius: '7px',
          background: 'rgba(16, 185, 129, 0.12)',
          border: '1px solid rgba(16, 185, 129, 0.3)',
          color: 'var(--text-success)',
          fontSize: '11.5px',
          display: 'flex',
          alignItems: 'center',
          gap: '7px',
        }}>
          <CheckCircle2 size={14} />
          <span>{successMsg}</span>
        </div>
      )}

      <div className="grid-2" style={{ gap: '14px', alignItems: 'start' }}>
        {/* Ping */}
        <div className="card" style={{ marginBottom: 0 }}>
          <div className="card-title">
            <div style={{ display: 'flex', alignItems: 'center', gap: '7px' }}>
              <Radio size={14} color="var(--accent-primary)" />
              <span>Ping (ICMP Echo)</span>
            </div>
            {pingResult && (
              <span className={`status-pill ${pingResult.received > 0 && !pingResult.error ? 'pass' : 'fail'}`}>
                {pingResult.received}/{pingResult.sent} {pingResult.sent === 1 ? 'reply' : 'replies'}
              </span>
            )}
          </div>

          {telemetry.status?.isRunning && telemetry.status.runningSource !== 'builtin' &&
            <p className="mobile-warning">A separate engine may answer locally and show 0 ms. Choose the NetPilot engine in Settings to measure the remote host.</p>}
          <form className="tool-inputs" aria-label="Ping"
            onChange={() => setPingResult(null)} onSubmit={e => { e.preventDefault(); void runPing(); }}>
            <input
              type="text"
              aria-label="Ping host" disabled={pingBusy}
              value={pingHost}
              onChange={e => setPingHost(e.target.value)}
              placeholder="hostname or IP"
              style={{ flex: '1 1 150px' }}
            />
            <select aria-label="Ping count" disabled={pingBusy} value={pingCount} onChange={e => setPingCount(Number(e.target.value))}>
              {PING_COUNTS.map(c => <option key={c} value={c}>{c} {c === 1 ? 'probe' : 'probes'}</option>)}
            </select>
            <select aria-label="Ping timeout" disabled={pingBusy} value={pingTimeout} onChange={e => setPingTimeout(Number(e.target.value))}>
              <option value={500}>0.5s timeout</option>
              <option value={1000}>1s timeout</option>
              <option value={2000}>2s timeout</option>
              <option value={5000}>5s timeout</option>
            </select>
            <button className="btn btn-primary btn-sm" type="submit" disabled={pingBusy || !pingHost.trim()}>
              {pingBusy ? 'Pinging...' : 'Ping'}
            </button>
          </form>

          {pingResult && (
            <div style={{ display: 'flex', flexDirection: 'column', gap: '8px' }}>
              {pingResult.error && (
                <div style={{ color: 'var(--text-danger)', fontSize: '11.5px' }}>{pingResult.error}</div>
              )}
              {!pingResult.error && <div style={{ display: 'grid', gridTemplateColumns: 'repeat(4, minmax(0, 1fr))', gap: '8px' }}>
                {[
                  { label: 'Loss', value: `${pingResult.packetLoss.toFixed(0)}%`, color: pingResult.packetLoss > 0 ? 'var(--text-danger)' : 'var(--text-success)' },
                  { label: 'Min', value: pingResult.received ? elapsed(pingResult.minMs) : '—', color: latencyColor(pingResult.minMs) },
                  { label: 'Avg', value: pingResult.received ? elapsed(pingResult.avgMs) : '—', color: latencyColor(pingResult.avgMs) },
                  { label: 'Max', value: pingResult.received ? elapsed(pingResult.maxMs) : '—', color: latencyColor(pingResult.maxMs) },
                ].map(item => (
                  <div key={item.label} style={{ backgroundColor: 'var(--bg-inset)', padding: '6px 8px', borderRadius: '4px' }}>
                    <div style={{ fontSize: '10px', color: 'var(--text-muted)' }}>{item.label}</div>
                    <div className="font-mono" style={{ fontSize: '13px', fontWeight: 700, color: item.color }}>{item.value}</div>
                  </div>
                ))}
              </div>}
              {pingResult.output && (
                <details>
                  <summary style={{ cursor: 'pointer', fontSize: '11px', color: 'var(--text-muted)' }}>Raw output</summary>
                  <pre className="font-mono" style={{
                    marginTop: '6px',
                    maxHeight: '150px',
                    overflow: 'auto',
                    fontSize: '10.5px',
                    whiteSpace: 'pre-wrap',
                    color: 'var(--text-secondary)',
                    backgroundColor: 'var(--bg-primary)',
                    borderRadius: '5px',
                    padding: '8px',
                  }}>{pingResult.output}</pre>
                </details>
              )}
            </div>
          )}
        </div>

        {/* DNS */}
        <div className="card" style={{ marginBottom: 0 }}>
          <div className="card-title">
            <div style={{ display: 'flex', alignItems: 'center', gap: '7px' }}>
              <Globe size={14} color="var(--text-info)" />
              <span>DNS Lookup</span>
            </div>
            {dnsResult && !dnsResult.error && (
              <span className="status-pill pass">{dnsResult.records.length} {dnsResult.records.length === 1 ? 'record' : 'records'} · {elapsed(dnsResult.durationMs)}</span>
            )}
          </div>

          <form className="tool-inputs" aria-label="DNS lookup"
            onChange={() => setDnsResult(null)} onSubmit={e => { e.preventDefault(); void runDns(); }}>
            <input
              type="text"
              aria-label="DNS host" disabled={dnsBusy}
              value={dnsHost}
              onChange={e => setDnsHost(e.target.value)}
              placeholder="hostname or IP"
              style={{ flex: '1 1 150px' }}
            />
            <select aria-label="DNS record type" disabled={dnsBusy} value={dnsType} onChange={e => setDnsType(e.target.value)}>
              {RECORD_TYPES.map(t => <option key={t} value={t}>{t}</option>)}
            </select>
            <button className="btn btn-primary btn-sm" type="submit" disabled={dnsBusy || !dnsHost.trim()}>
              {dnsBusy ? 'Resolving...' : 'Resolve'}
            </button>
          </form>

          {dnsResult && (
            <div style={{ display: 'flex', flexDirection: 'column', gap: '6px' }}>
              {dnsResult.error && <div style={{ color: 'var(--text-danger)', fontSize: '11.5px' }}>{dnsResult.error}</div>}
              {dnsResult.records.length === 0 && !dnsResult.error && (
                <div style={{ color: 'var(--text-muted)', fontSize: '11.5px' }}>No records returned.</div>
              )}
              {dnsResult.records.map((record, idx) => (
                <div key={`${record}-${idx}`} className="font-mono" style={{
                  fontSize: '11.5px',
                  color: 'var(--text-strong)',
                  backgroundColor: 'var(--bg-primary)',
                  border: '1px solid var(--border-color)',
                  borderRadius: '4px',
                  padding: '4px 8px',
                  wordBreak: 'break-all',
                }}>
                  {record}
                </div>
              ))}
            </div>
          )}
        </div>
      </div>

      <div className="grid-2" style={{ gap: '14px', alignItems: 'start' }}>
        {/* TCP port */}
        <div className="card" style={{ marginBottom: 0 }}>
          <div className="card-title">
            <div style={{ display: 'flex', alignItems: 'center', gap: '7px' }}>
              <Server size={14} color="var(--text-purple)" />
              <span>TCP Port Check</span>
            </div>
            {portResult && (
              <span className={`status-pill ${portResult.open ? 'pass' : 'fail'}`}>
                {portResult.open ? 'OPEN' : 'UNREACHABLE'}
              </span>
            )}
          </div>

          <form className="tool-inputs" aria-label="TCP port check"
            onChange={() => setPortResult(null)} onSubmit={e => { e.preventDefault(); void runPort(); }}>
            <input
              type="text"
              aria-label="TCP host" disabled={portBusy}
              value={portHost}
              onChange={e => setPortHost(e.target.value)}
              placeholder="hostname or IP"
              style={{ flex: '1 1 150px' }}
            />
            <input
              type="number"
              min={1}
              max={65535}
              aria-label="TCP port" disabled={portBusy}
              value={port}
              onChange={e => setPort(e.target.value)}
              style={{ width: '90px' }}
            />
            <select aria-label="TCP timeout" disabled={portBusy} value={portTimeout} onChange={e => setPortTimeout(Number(e.target.value))}>
              <option value={1000}>1s timeout</option>
              <option value={3000}>3s timeout</option>
              <option value={10000}>10s timeout</option>
            </select>
            <button className="btn btn-primary btn-sm" type="submit" disabled={portBusy || !portHost.trim() || !validPort(port)}>
              {portBusy ? 'Checking...' : 'Check'}
            </button>
          </form>

          {portResult && (
            <div style={{ fontSize: '11.5px', display: 'flex', flexDirection: 'column', gap: '4px' }}>
              <div style={{ display: 'flex', alignItems: 'center', gap: '6px', color: portResult.open ? 'var(--text-success)' : 'var(--text-danger)' }}>
                {portResult.open ? <CheckCircle2 size={13} /> : <AlertCircle size={13} />}
                <span>
                  {portResult.host.includes(':') && !portResult.host.startsWith('[') ? `[${portResult.host}]` : portResult.host}:{portResult.port} is {portResult.open ? 'open' : 'unreachable'}
                  {portResult.open ? ` · handshake ${elapsed(portResult.latencyMs)}` : ''}
                </span>
              </div>
              {portResult.error && <div className="font-mono" style={{ color: 'var(--text-muted)', fontSize: '10.5px', wordBreak: 'break-all' }}>{portResult.error}</div>}
            </div>
          )}
        </div>

        {/* Wake-on-LAN */}
        <div className="card" style={{ marginBottom: 0 }}>
          <div className="card-title">
            <div style={{ display: 'flex', alignItems: 'center', gap: '7px' }}>
              <Power size={14} color="var(--accent-warning)" />
              <span>Wake-on-LAN</span>
            </div>
            <span className="status-pill warn">MAGIC PACKET</span>
          </div>

          <div className="wol-inputs">
            <div style={{ display: 'flex', gap: '8px' }}>
              <input
                type="text"
                aria-label="Target MAC address" disabled={wolBusy}
                value={wolMac}
                onChange={e => setWolMac(e.target.value)}
                placeholder="MAC address (00:11:22:33:44:55)"
                style={{ flex: 1 }}
              />
              <input
                type="number"
                min={1}
                max={65535}
                aria-label="Wake-on-LAN port" disabled={wolBusy}
                value={wolPort}
                onChange={e => setWolPort(e.target.value)}
                style={{ width: '80px' }}
              />
            </div>
            <div style={{ display: 'flex', gap: '8px' }}>
              <input
                type="text"
                aria-label="Wake-on-LAN broadcast address" disabled={wolBusy}
                value={wolBroadcast}
                onChange={e => setWolBroadcast(e.target.value)}
                placeholder="Broadcast address (255.255.255.255)"
                style={{ flex: 1 }}
              />
              <button className="btn btn-primary btn-sm" onClick={runWol} disabled={blockedWol}>
                {wolBusy ? 'Sending...' : 'Send'}
              </button>
            </div>
          </div>
          <p style={{ fontSize: '11px', color: 'var(--text-muted)' }}>
            {dryRun && <strong>Switch to Live Mode in Settings to send a packet. </strong>}
            Wake-on-LAN must be enabled in the target machine's BIOS/UEFI and adapter settings. Use a subnet-directed
            broadcast address (for example 192.168.1.255) when the target is on another VLAN.
          </p>
        </div>
      </div>

      {/* Adapter friendly names */}
      <div className="card" style={{ marginBottom: 0 }}>
        <div className="card-title">
          <div style={{ display: 'flex', alignItems: 'center', gap: '7px' }}>
            <Wifi size={14} color="var(--text-success)" />
            <span>Adapter Friendly Names ({interfaces.length})</span>
          </div>
          <button className="btn btn-secondary btn-sm" onClick={() => void refresh()}>
            <Search size={12} />
            <span>Refresh</span>
          </button>
        </div>

        <p style={{ fontSize: '11.5px', color: 'var(--text-muted)', marginBottom: '10px' }}>
          Give adapters a recognizable name (for example "Home Fiber" or "5G Hotspot"). The system interface name stays
          unchanged for routing rules and the net-merge engine.
        </p>

        <div style={{ overflowX: 'auto' }}><table className="data-table">
          <thead>
            <tr>
              <th>Adapter</th>
              <th>System Name</th>
              <th>Friendly Name</th>
              <th style={{ textAlign: 'right' }}>Actions</th>
            </tr>
          </thead>
          <tbody>
            {interfaces.length === 0 ? (
              <tr>
                <td colSpan={4} style={{ textAlign: 'center', padding: '16px', color: 'var(--text-muted)' }}>
                  No adapters detected.
                </td>
              </tr>
            ) : (
              interfaces.map(iface => (
                <tr key={iface.name}>
                  <td>
                    <div style={{ display: 'flex', alignItems: 'center', gap: '8px' }}>
                      <span className={`beszel-dot ${iface.isUp ? 'online' : 'down'}`} />
                      <div>
                        <div style={{ fontWeight: 600, color: 'var(--text-primary)' }}>{iface.displayName || iface.name}</div>
                        <div style={{ fontSize: '10.5px', color: 'var(--text-muted)' }}>
                          {iface.ip || 'Unassigned'}{iface.isDefault ? ' · OS default' : ''}
                        </div>
                      </div>
                    </div>
                  </td>
                  <td className="font-mono" style={{ fontSize: '11px', color: 'var(--text-secondary)' }}>{iface.name}</td>
                  <td>
                    <input
                      type="text"
                      aria-label={`Friendly name for ${iface.name}`}
                      disabled={labelBusy === iface.name}
                      value={labelDraft[iface.name] ?? iface.label ?? ''}
                      onChange={e => setLabelDraft(prev => ({ ...prev, [iface.name]: e.target.value }))}
                      placeholder="Optional friendly name"
                      style={{ width: '100%', minWidth: '140px' }}
                      onKeyDown={e => { if (e.key === 'Enter') saveLabel(iface.name); }}
                    />
                  </td>
                  <td style={{ textAlign: 'right' }}>
                    <div style={{ display: 'flex', gap: '6px', justifyContent: 'flex-end' }}>
                      <button
                        className="btn btn-primary btn-sm"
                        onClick={() => saveLabel(iface.name)}
                        aria-label={`Save friendly name for ${iface.name}`}
                        disabled={!!labelBusy || labelDraft[iface.name] == null}
                        title="Save friendly name"
                      >
                        <Save size={12} />
                      </button>
                      <button
                        className="btn btn-secondary btn-sm"
                        onClick={() => saveLabel(iface.name, true)}
                        title="Clear friendly name"
                        aria-label={`Clear friendly name for ${iface.name}`}
                        disabled={!!labelBusy || !iface.label}
                      >
                        <Trash2 size={12} />
                      </button>
                    </div>
                  </td>
                </tr>
              ))
            )}
          </tbody>
        </table></div>
      </div>

      <div style={{ display: 'flex', alignItems: 'center', gap: '6px', fontSize: '10.5px', color: 'var(--text-muted)' }}>
        <Activity size={12} />
        Diagnostics use the host's native network stack and do not change any routes or adapter settings.
      </div>
    </div>
  );
};
