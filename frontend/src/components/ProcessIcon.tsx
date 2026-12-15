import { memo, useState } from 'react';
import { Code, Cpu, Globe, Server, Shield, Terminal } from 'lucide-react';
import { ProcessInfo } from '../api/wails';

const icons = new Map([['code', Code], ['globe', Globe], ['shield', Shield], ['server', Server], ['terminal', Terminal]]);

export const ProcessIcon = memo(({ pid, executable, iconHint }: Pick<ProcessInfo, 'pid' | 'executable' | 'iconHint'>) => {
  const Fallback = icons.get(iconHint) ?? Cpu;
  const [missing, setMissing] = useState('');
  const url = `/api/applications/icon?${new URLSearchParams({ pid: String(pid), executable })}`;
  const canLoad = /^(\/|[a-z]:[\\/]|\\\\)/i.test(executable);
  return <span className="process-icon" aria-hidden="true">
    {canLoad && missing !== url
      ? <img src={url} alt="" width={20} height={20} loading="lazy" decoding="async" onError={() => setMissing(url)} />
      : <Fallback size={15} />}
  </span>;
});
