// Charts drawn by hand, so each one is exactly what the page needs and
// nothing is loaded from elsewhere.
import { useEffect, useId, useRef, useState } from "react";

// useWidth is how wide an element is now, so a chart is drawn at its true
// size and its text is never stretched.
function useWidth<T extends HTMLElement>(start: number) {
  const ref = useRef<T>(null);
  const [width, setWidth] = useState(start);
  useEffect(() => {
    if (!ref.current) return;
    const watch = new ResizeObserver(([entry]) => setWidth(Math.max(240, Math.round(entry.contentRect.width))));
    watch.observe(ref.current);
    return () => watch.disconnect();
  }, []);
  return [ref, width] as const;
}

const smooth = (points: [number, number][]) => points.reduce((d, [x, y], i) => {
  if (i === 0) return `M${x},${y}`;
  const [px, py] = points[i - 1], mid = (px + x) / 2;
  return `${d} C${mid},${py} ${mid},${y} ${x},${y}`;
}, "");

// Spark is a small line of how a number went, with light under it.
export function Spark({ values, color = "#fff", width = 120, height = 36 }: { values: number[]; color?: string; width?: number; height?: number }) {
  const id = useId();
  if (values.length < 2) return <svg width={width} height={height} />;
  const max = Math.max(...values, 1e-9), min = Math.min(...values, 0);
  const points = values.map((v, i) => [(i / (values.length - 1)) * width, height - 3 - ((v - min) / (max - min || 1)) * (height - 8)] as [number, number]);
  const line = smooth(points);
  return (
    <svg width={width} height={height} className="overflow-visible">
      <defs><linearGradient id={id} x1="0" y1="0" x2="0" y2="1"><stop offset="0" stopColor={color} stopOpacity="0.28" /><stop offset="1" stopColor={color} stopOpacity="0" /></linearGradient></defs>
      <path d={`${line} L${width},${height} L0,${height} Z`} fill={`url(#${id})`} />
      <path d={line} fill="none" stroke={color} strokeWidth="1.5" strokeLinecap="round" />
      <circle cx={points.at(-1)![0]} cy={points.at(-1)![1]} r="2.5" fill={color} />
    </svg>
  );
}

export type Bar = { label: string; parts: { value: number; color: string; name: string }[] };

// Bars is counts over time, each bar split by how things ended.
export function Bars({ bars, height = 150 }: { bars: Bar[]; height?: number }) {
  const [over, setOver] = useState<number | null>(null);
  const max = Math.max(1, ...bars.map((b) => b.parts.reduce((sum, p) => sum + p.value, 0)));
  const lines = [0.25, 0.5, 0.75, 1];
  return (
    <div className="relative" style={{ height: height + 22 }}>
      {lines.map((f) => <div key={f} className="absolute inset-x-0 border-t border-dashed border-edge" style={{ top: height - f * height }} />)}
      <div className="absolute inset-x-0 top-0 flex items-end gap-[3px]" style={{ height }}>
        {bars.map((bar, i) => {
          const total = bar.parts.reduce((sum, p) => sum + p.value, 0);
          return (
            <div key={i} className="group relative flex-1 max-w-[44px] flex flex-col justify-end h-full" onMouseEnter={() => setOver(i)} onMouseLeave={() => setOver(null)}>
              <div className="flex flex-col-reverse rounded-[3px] overflow-hidden transition-all duration-500" style={{ height: `${(total / max) * 100}%`, minHeight: total ? 3 : 0, opacity: over === null || over === i ? 1 : 0.35 }}>
                {bar.parts.filter((p) => p.value).map((p) => <div key={p.name} style={{ flex: p.value, background: p.color }} />)}
              </div>
              {over === i && total > 0 && (
                <div className="absolute bottom-full left-1/2 -translate-x-1/2 mb-2 z-10 whitespace-nowrap rounded-lg border border-rim bg-steel px-2.5 py-1.5 text-[12px] shadow-2xl">
                  <div className="text-ash mb-0.5">{bar.label}</div>
                  {bar.parts.filter((p) => p.value).map((p) => <div key={p.name} className="flex items-center gap-2"><span className="w-1.5 h-1.5 rounded-full" style={{ background: p.color }} />{p.value} {p.name}</div>)}
                </div>
              )}
            </div>
          );
        })}
      </div>
      <div className="absolute inset-x-0 bottom-0 flex justify-between label"><span>{bars[0]?.label}</span><span>{bars.at(-1)?.label}</span></div>
    </div>
  );
}

export type Series = { name: string; color: string; points: [number, number][]; dashed?: boolean; dots?: boolean };

// Lines is numbers over time, with the limit they must stay under.
export function Lines({ series, limit, unit = "", height = 180, ticks }: { series: Series[]; limit?: number; unit?: string; height?: number; ticks?: (x: number) => string }) {
  const id = useId();
  const [ref, width] = useWidth<HTMLDivElement>(640);
  const pad = { l: 52, r: 14, t: 14, b: 22 };
  const all = series.flatMap((s) => s.points);
  const xs = all.map((p) => p[0]), ys = all.map((p) => p[1]);
  // The axis spans the readings: times in milliseconds since 1970 or a
  // count from 0, whichever the series holds.
  const x0 = xs.length ? Math.min(...xs) : 0, x1 = xs.length ? Math.max(...xs) : 0, y1 = Math.max(...ys, limit ?? 0, 0) * 1.25 || 1;
  const X = (x: number) => pad.l + ((x - x0) / (x1 - x0 || 1)) * (width - pad.l - pad.r);
  const Y = (y: number) => height - pad.b - (y / y1) * (height - pad.t - pad.b);
  const marks = x0 === x1 ? [x0] : [x0, (x0 + x1) / 2, x1];
  return (
    <div ref={ref} className="w-full">
    <svg width={width} height={height} className="block">
      <defs>{series.map((s, i) => <linearGradient key={i} id={`${id}-${i}`} x1="0" y1="0" x2="0" y2="1"><stop offset="0" stopColor={s.color} stopOpacity="0.2" /><stop offset="1" stopColor={s.color} stopOpacity="0" /></linearGradient>)}</defs>
      {[0, 0.5, 1].map((f) => (
        <g key={f}>
          <line x1={pad.l} x2={width - pad.r} y1={Y(y1 * f)} y2={Y(y1 * f)} stroke="rgba(255,255,255,0.06)" />
          <text x={pad.l - 8} y={Y(y1 * f) + 4} textAnchor="end" className="fill-smoke font-mono" fontSize="10">{(y1 * f).toFixed(y1 < 10 ? 1 : 0)}{unit}</text>
        </g>
      ))}
      {limit != null && (
        <g>
          <line x1={pad.l} x2={width - pad.r} y1={Y(limit)} y2={Y(limit)} stroke="var(--color-stop)" strokeDasharray="4 4" strokeOpacity="0.7" />
          <text x={width - pad.r} y={Y(limit) - 5} textAnchor="end" fontSize="10" className="fill-stop font-mono">limit {limit}{unit}</text>
        </g>
      )}
      {series.map((s, i) => {
        const points = s.points.map(([x, y]) => [X(x), Y(y)] as [number, number]);
        if (s.dots) return <g key={i}>{points.map(([x, y], j) => <circle key={j} cx={x} cy={y} r="4.5" fill="var(--color-ink)" stroke={s.color} strokeWidth="2" style={{ filter: `drop-shadow(0 0 5px ${s.color})` }} />)}</g>;
        if (points.length < 2) return points[0] ? <circle key={i} cx={points[0][0]} cy={points[0][1]} r="3" fill={s.color} /> : null;
        const line = smooth(points);
        return (
          <g key={i}>
            {!s.dashed && <path d={`${line} L${points.at(-1)![0]},${height - pad.b} L${points[0][0]},${height - pad.b} Z`} fill={`url(#${id}-${i})`} />}
            <path d={line} fill="none" stroke={s.color} strokeWidth="1.75" strokeLinecap="round" strokeDasharray={s.dashed ? "3 5" : undefined} />
            <circle cx={points.at(-1)![0]} cy={points.at(-1)![1]} r="3" fill={s.color} />
          </g>
        );
      })}
      {ticks && marks.map((x, i) => <text key={i} x={X(x)} y={height - 5} textAnchor={i === 0 ? "start" : i === 2 ? "end" : "middle"} fontSize="10" className="fill-smoke font-mono">{ticks(x)}</text>)}
    </svg>
    </div>
  );
}

// Ring is how much of something is done or left.
export function Ring({ value, size = 44, color = "#fff", children }: { value: number; size?: number; color?: string; children?: React.ReactNode }) {
  const r = size / 2 - 3, around = 2 * Math.PI * r;
  return (
    <span className="relative inline-grid place-items-center" style={{ width: size, height: size }}>
      <svg width={size} height={size} className="-rotate-90 overflow-visible">
        <circle cx={size / 2} cy={size / 2} r={r} fill="none" stroke="rgba(255,255,255,0.08)" strokeWidth="2.5" />
        <circle cx={size / 2} cy={size / 2} r={r} fill="none" stroke={color} strokeWidth="2.5" strokeLinecap="round" strokeDasharray={around} strokeDashoffset={around * (1 - Math.max(0, Math.min(1, value)))} style={{ transition: "stroke-dashoffset 1s linear", filter: `drop-shadow(0 0 4px ${color})` }} />
      </svg>
      <span className="absolute text-[10.5px] font-mono text-ash">{children}</span>
    </span>
  );
}
