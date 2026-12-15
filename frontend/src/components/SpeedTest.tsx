import { useRef, useState } from 'react';
import { Square, Zap } from 'lucide-react';
import { api, type InterfaceInfo, type SpeedtestResult } from '../api/wails';

const gradeColors: Record<string, string> = {
  A: 'var(--accent-primary)', B: 'var(--text-info)', C: 'var(--text-warning)', D: 'var(--text-warning)', F: 'var(--text-danger)',
};
const throughput = (value: number) => value <= 0 ? '—' : value >= 1 ? `${value.toFixed(1)} Mbps` : `${Math.round(value * 1000)} Kbps`;
const latency = (value: number) => value <= 0 ? '—' : `${value.toFixed(1)} ms`;
const allowanceMiB = 10;

type Props = { links: InterfaceInfo[]; selected: string; proxyReady: boolean };

export function SpeedTest({ links, selected, proxyReady }: Props) {
  const [results, setResults] = useState<SpeedtestResult[]>([]);
  const [target, setTarget] = useState('');
  const [duration, setDuration] = useState(5);
  const [compare, setCompare] = useState(false);
  const [running, setRunning] = useState(false);
  const [cancelling, setCancelling] = useState(false);
  const [message, setMessage] = useState('');
  const [error, setError] = useState('');
  const currentRun = useRef('');
  const names = links.map(link => link.name);
  const suggested = selected || links.find(link => link.isDefault)?.name || names[0] || '';
  const chosen = target || suggested;
  const all = chosen === '*';
  const available = all ? names.length > 0 : names.includes(chosen);
  const adapters = all ? names : [chosen];
  const includeMerged = compare && proxyReady;
  const count = adapters.length + Number(includeMerged);

  async function run() {
    if (currentRun.current || !available) return;
    const id = crypto.getRandomValues(new Uint32Array(4)).join('-');
    currentRun.current = id;
    setRunning(true);
    setError('');
    setMessage(`Measuring ${adapters.join(', ')}${includeMerged ? ' and the SOCKS5 pool' : ''}…`);
    setResults([]);
    try {
      const rows = await api.runSpeedtest({ id, adapters, durationSec: duration, streams: 4, maxMB: allowanceMiB, includeMerged });
      const cancelled = rows.some(row => row.error === 'Speed test cancelled') || rows.length < count;
      setMessage(cancelled ? 'Test stopped. Completed results are shown below.' : '');
      setResults(rows);
    } catch (err) {
      setMessage('');
      setError(err instanceof Error ? err.message : String(err));
    } finally {
      currentRun.current = '';
      setRunning(false);
      setCancelling(false);
    }
  }

  async function cancel() {
    const id = currentRun.current;
    if (!id) return;
    setCancelling(true);
    try {
      const stopped = await api.cancelSpeedtest(id);
      if (!stopped && currentRun.current === id) {
        setCancelling(false);
        setError('Could not confirm cancellation. Try again if the test is still running.');
      }
    } catch (err) {
      if (currentRun.current === id) {
        setCancelling(false);
        setError(err instanceof Error ? err.message : String(err));
      }
    }
  }

  return <details className="card mobile-details">
    <summary>Link speed &amp; bufferbloat</summary>
    <div className="mobile-actions benchmark-controls">
      <label>Test connection
        <select value={target} onChange={event => setTarget(event.target.value)} disabled={running}>
          <option value="">{selected ? 'Phone hotspot' : 'Suggested link'}{suggested ? ` · ${suggested}` : ''}</option>
          {target && !all && !available && <option value={target} disabled>{target} · disconnected</option>}
          {links.map(link => <option key={link.name} value={link.name}>{link.displayName || link.name}</option>)}
          <option value="*">All eligible links ({links.length})</option>
        </select>
      </label>
      <label>Per direction
        <select value={duration} disabled={running} onChange={e => setDuration(Number(e.target.value))}>
          {[3, 5, 10].map(seconds => <option key={seconds} value={seconds}>{seconds} s</option>)}
        </select>
      </label>
      <label className="mobile-check">
        <input type="checkbox" disabled={!proxyReady || running} checked={includeMerged} onChange={e => setCompare(e.target.checked)} />
        Compare SOCKS5 pool
      </label>
      {running ? <button type="button" className="btn btn-danger btn-sm" disabled={cancelling} onClick={() => void cancel()}>
        <Square size={12} /> {cancelling ? 'Stopping…' : 'Cancel test'}
      </button> : <button type="button" className="btn btn-primary btn-sm" onClick={() => void run()} disabled={!available}>
        <Zap size={12} /> Run speed test
      </button>}
    </div>
    {available
      ? <p className="rule-editor-note">Cloudflare test · Up to {allowanceMiB} MiB per direction per link, {2 * allowanceMiB * count} MiB total plus network overhead. Mobile data charges may apply.</p>
      : <p className="mobile-warning">Select a connected link available to NetPilot. A disconnected link will never be replaced with another adapter during a test.</p>}
    {!proxyReady && <p className="rule-editor-note">Start the local SOCKS5 proxy in Net-Merge to compare with the pool.</p>}
    {message && <p className="rule-editor-note" role="status">{message}</p>}
    {error && <p className="mobile-message mobile-error" role="alert">{error}</p>}
    {results.length > 0 && <div className="benchmark-results">
      <table className="data-table">
        <thead><tr><th>Adapter</th><th>Download</th><th>Upload</th><th>Idle</th><th>Loaded</th><th>Bufferbloat</th></tr></thead>
        <tbody>{results.map(r => <tr key={r.adapter}>
          <td>{r.adapter === 'net-merge' ? 'SOCKS5 pool' : r.adapter || 'Test'}</td>
          <td className="font-mono">{throughput(r.downMbps)}</td>
          <td className="font-mono">{throughput(r.upMbps)}</td>
          <td className="font-mono">{latency(r.idleMs)}</td>
          <td className="font-mono">{latency(r.loadedMs)}</td>
          <td>{r.error || !r.grade
            ? <span className="benchmark-failure">{r.error || 'Unavailable'}</span>
            : <span className="status-pill" style={{ color: gradeColors[r.grade], borderColor: gradeColors[r.grade] }}>
              {r.grade} · +{Math.round(r.bufferbloatMs)} ms
            </span>}</td>
        </tr>)}</tbody>
      </table>
      <p className="rule-editor-note">Bufferbloat is the increase in latency during download. A smaller increase is better for calls and games.</p>
    </div>}
  </details>;
}
