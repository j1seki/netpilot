import { useId } from 'react';
import type { TrafficSample } from '../api/telemetry';
import { formatProcessRate } from '../processes';

const width = 500;
const bottom = 100;

export function SimpleTrafficChart({ samples, routed }: { samples: TrafficSample[]; routed: boolean }) {
  const id = useId().replace(/:/g, '');
  const series = samples.map(sample => ({ at: sample.at, ...(routed ? sample.routed : sample.host) }));
  const last = series[series.length - 1];
  if (!last) return <div className="simple-chart-empty">Waiting for traffic samples…</div>;

  const peak = Math.max(...series.map(p => Math.max(p.rx, p.tx)));
  const scale = peak || 1;
  const span = Math.max(5000, last.at - series[0].at);
  const x = (at: number) => width * (1 - (last.at - at) / span);
  const y = (value: number) => bottom - 94 * value / scale;
  const firstX = x(series[0].at);
  const duration = Math.round((last.at - series[0].at) / 1000);
  const caption = duration ? `Last ${duration} s` : 'First sample';

  return <>
    <svg className="simple-chart" viewBox={`0 0 ${width} 104`} preserveAspectRatio="none" role="img"
      aria-label={`${caption}. Peak rate ${formatProcessRate(peak)}. Download ${formatProcessRate(last.rx)}, upload ${formatProcessRate(last.tx)}.`}>
      {(['rx', 'tx'] as const).map(direction => {
        const color = direction === 'rx' ? 'var(--text-info)' : 'var(--accent-warning)';
        const gradient = `${id}-area-${direction}`;
        let path = `M${firstX} ${y(series[0][direction])}`;
        for (let i = 1; i < series.length; i++) {
          const prev = series[i - 1];
          const point = series[i];
          const mid = (x(prev.at) + x(point.at)) / 2;
          path += ` C${mid} ${y(prev[direction])} ${mid} ${y(point[direction])} ${x(point.at)} ${y(point[direction])}`;
        }
        return <g key={direction}>
          <defs>
            <linearGradient id={gradient} x1="0" x2="0" y1="0" y2="1">
              <stop offset="0" stopColor={color} stopOpacity=".2" />
              <stop offset="1" stopColor={color} stopOpacity=".02" />
            </linearGradient>
          </defs>
          <path d={`${path} L${width} ${bottom} L${firstX} ${bottom} Z`} fill={`url(#${gradient})`} />
          <path d={path} fill="none" stroke={color} strokeWidth="1.8" vectorEffect="non-scaling-stroke" />
          <circle cx={width} cy={y(last[direction])} r="3" fill={color} />
        </g>;
      })}
    </svg>
    <div className="simple-chart-caption"><span>{caption}</span>
      <span>{peak ? `Peak · ${formatProcessRate(peak)}` : 'No traffic measured'}</span>
    </div>
  </>;
}
