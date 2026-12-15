import { useRef, useState } from 'react';
import { RotateCcw, Trash2 } from 'lucide-react';
import { api, type RuleRecord } from '../api/wails';

export function ruleTitle(rule: RuleRecord) {
  return rule.appName || rule.appPath.split(/[\\/]/).filter(Boolean).pop() || rule.domainPattern || 'Routing policy';
}

export function RuleAction({ rule, refresh, reset = false }: {
  rule: RuleRecord;
  refresh: () => Promise<void>;
  reset?: boolean;
}) {
  const dialog = useRef<HTMLDialogElement>(null);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState('');
  const label = reset ? 'Reset rule usage' : 'Delete policy';
  const apply = async () => {
    setBusy(true);
    setError('');
    try {
      if (reset) await api.resetRuleUsage(rule.id);
      else await api.deleteRule(rule.id);
      dialog.current?.close();
      await refresh();
    } catch (err) {
      setError(err instanceof Error ? err.message : String(err));
    } finally {
      setBusy(false);
    }
  };
  return <>
    <button type="button" aria-label={label} title={label} className={reset ? 'rule-action' : 'rule-action remove'}
      onClick={() => { setError(''); dialog.current?.showModal(); }}>
      {reset ? <RotateCcw size={14} /> : <Trash2 size={14} />}
    </button>
    <dialog className="rule-editor-dialog rule-confirm" ref={dialog} aria-label={label} onCancel={e => { if (busy) e.preventDefault(); }}>
      <div className="card rule-editor">
        <h3>{label} for {ruleTitle(rule)}?</h3>
        <p>{reset ? 'New matching connections will have the full quota again. This clears only this policy’s counter.'
          : 'This removes the route and its usage counter. Other matching policies may apply to new connections.'}</p>
        {error && <p role="alert" className="mobile-error">{error}</p>}
        <div className="rule-editor-actions">
          <button type="button" className="btn btn-secondary btn-sm" disabled={busy} onClick={() => dialog.current?.close()}>Cancel</button>
          <button type="button" className="btn btn-danger btn-sm" disabled={busy} onClick={apply}>{busy ? 'Saving…' : label}</button>
        </div>
      </div>
    </dialog>
  </>;
}
