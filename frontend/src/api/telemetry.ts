import { useCallback, useEffect, useRef, useState } from 'react';
import { api, subscribeTelemetry, type InterfaceInfo, type NetMergeSlotStats, type TelemetryPayload } from './wails';

export type TrafficPoint = { rx: number; tx: number };
export type TrafficSample = {
  at: number;
  host: TrafficPoint;
  routed: TrafficPoint;
  adapters: Record<string, TrafficPoint>;
};

const empty: InterfaceInfo[] = [];
const sampleLimit = 60;

export function physicalLinks(links: InterfaceInfo[]) {
  return links.filter(link => !link.isVirtual || link.eligible);
}

export function uplinkHealth(slot: NetMergeSlotStats, ipv6Mode?: string) {
  if (!slot.Present) return 'Offline';
  const v6 = ipv6Mode !== 'off' && slot.State6;
  if (slot.State === 'up' || v6 === 'up') return 'Online';
  if (slot.State === 'checking' || v6 === 'checking') return 'Checking';
  return 'No internet';
}

function sample(payload: TelemetryPayload): TrafficSample {
  const adapters: Record<string, TrafficPoint> = Object.create(null);
  const host = { rx: 0, tx: 0 };
  for (const link of payload.interfaces) {
    const rx = link.rxMbps || 0;
    const tx = link.txMbps || 0;
    adapters[link.name] = { rx, tx };
    if (!link.isVirtual || link.eligible) {
      host.rx += rx;
      host.tx += tx;
    }
  }
  const routed = { rx: 0, tx: 0 };
  for (const slot of payload.netMerge.nics ?? []) {
    routed.rx += (slot.RateIn || 0) * 8 / 1_000_000;
    routed.tx += (slot.RateOut || 0) * 8 / 1_000_000;
  }
  return { at: Date.parse(payload.at), host, routed, adapters };
}

// Share one stream across both workspaces. Post-action refreshes replace
// the current second, so extra clicks cannot accelerate the chart.
export function useTelemetry() {
  const [data, setData] = useState<TelemetryPayload | null>(null);
  const [history, setHistory] = useState<TrafficSample[]>([]);
  const [error, setError] = useState('');
  const latest = useRef(0);
  const lastFrame = useRef(-Infinity);
  const receive = useCallback((payload: TelemetryPayload) => {
    if (!payload?.netMerge?.config || !Array.isArray(payload.interfaces)) return;
    const next = sample(payload);
    if (!Number.isFinite(next.at)) return;
    // Ignore an older in-flight refresh. A large backwards clock correction
    // (for example after VM resume) starts a new timeline.
    if (next.at < latest.current) {
      if (latest.current - next.at < 5000) return;
      setHistory([]);
    }
    latest.current = next.at;
    setData(payload);
    setError('');
    setHistory(previous => {
      const last = previous[previous.length - 1];
      if (last && Math.floor(last.at / 1000) === Math.floor(next.at / 1000)) return [...previous.slice(0, -1), next];
      return [...previous.filter(p => next.at - p.at < 60_000).slice(1 - sampleLimit), next];
    });
  }, []);

  const refresh = useCallback(async () => {
    const when = latest.current;
    try {
      const next = await api.getTelemetry();
      receive(next);
      return next.netMerge;
    } catch (err) {
      if (when === latest.current) setError(err instanceof Error ? err.message : String(err));
    }
  }, [receive]);

  useEffect(() => {
    let disposed = false;
    let polling = false;
    const stop = subscribeTelemetry(payload => {
      if (disposed) return;
      lastFrame.current = performance.now();
      receive(payload);
    });
    const fallback = async () => {
      if (polling || performance.now() - lastFrame.current < 2200) return;
      polling = true;
      await refresh();
      polling = false;
    };
    const initial = setTimeout(fallback, 250);
    const timer = setInterval(fallback, 1000);
    return () => {
      disposed = true;
      stop();
      clearTimeout(initial);
      clearInterval(timer);
    };
  }, [receive, refresh]);

  return {
    data, error, history, refresh,
    status: data?.netMerge ?? null,
    interfaces: data?.interfaces ?? empty,
    dryRun: data?.mode.currentMode === 'DRY_RUN',
  };
}

export type Telemetry = ReturnType<typeof useTelemetry>;
export type LiveViewProps = { active: boolean; telemetry: Telemetry };
