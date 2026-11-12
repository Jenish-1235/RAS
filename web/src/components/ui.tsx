import { type ButtonHTMLAttributes, type ReactNode, useEffect, useRef, useState } from "react";
import { Dialog, Tooltip } from "radix-ui";
import { X } from "lucide-react";
import type { Mood } from "../lib/format";

export const cx = (...parts: (string | false | null | undefined)[]) => parts.filter(Boolean).join(" ");

export const tone: Record<Mood, string> = { moving: "#ffffff", waiting: "var(--color-wait)", live: "var(--color-go)", stopped: "var(--color-stop)", past: "var(--color-smoke)" };

type ButtonProps = ButtonHTMLAttributes<HTMLButtonElement> & { kind?: "solid" | "line" | "ghost" | "danger"; size?: "sm" | "md" };
export function Button({ kind = "line", size = "md", className, ...rest }: ButtonProps) {
  const kinds = {
    solid: "bg-chalk text-ink hover:bg-white shadow-[0_0_0_1px_rgba(255,255,255,0.9),0_8px_24px_-8px_rgba(255,255,255,0.35)]",
    line: "border border-rim text-chalk hover:bg-white/6 hover:border-white/30",
    ghost: "text-ash hover:text-chalk hover:bg-white/5",
    danger: "border border-stop/40 text-stop hover:bg-stop/10",
  };
  return <button {...rest} className={cx("inline-flex items-center justify-center gap-1.5 rounded-lg font-medium whitespace-nowrap transition disabled:opacity-40 disabled:pointer-events-none active:scale-[0.98]", size === "sm" ? "h-7 px-2.5 text-[12.5px]" : "h-9 px-3.5 text-[13.5px]", kinds[kind], className)} />;
}

// Light is a state shown the way a panel lamp shows it: a dot that glows.
export function Light({ mood, pulse, size = 8 }: { mood: Mood; pulse?: boolean; size?: number }) {
  return (
    <span className="relative inline-flex shrink-0" style={{ width: size, height: size }}>
      {pulse && <span className="absolute inset-0 rounded-full animate-breathe" style={{ background: tone[mood] }} />}
      <span className="relative rounded-full w-full h-full" style={{ background: tone[mood], boxShadow: mood === "past" ? "none" : `0 0 10px ${tone[mood]}` }} />
    </span>
  );
}

export function StateChip({ mood, children }: { mood: Mood; children: ReactNode }) {
  return (
    <span className="inline-flex items-center gap-2 rounded-full border border-edge bg-white/[0.03] pl-2 pr-2.5 h-6 text-[12px] whitespace-nowrap" style={{ color: mood === "past" ? "var(--color-ash)" : tone[mood] }}>
      <Light mood={mood} pulse={mood === "moving" || mood === "waiting"} size={6} />
      {mood === "moving" ? <span className="sweep">{children}</span> : children}
    </span>
  );
}

export function Panel({ className, children, ...rest }: { className?: string; children: ReactNode } & React.HTMLAttributes<HTMLDivElement>) {
  return <div {...rest} className={cx("panel", className)}>{children}</div>;
}

export function PanelHead({ title, note, right }: { title: ReactNode; note?: ReactNode; right?: ReactNode }) {
  return (
    <div className="flex items-center gap-3 px-5 h-12 border-b border-edge">
      <h2 className="text-[13.5px] font-medium">{title}</h2>
      {note != null && <span className="label">{note}</span>}
      <div className="ml-auto flex items-center gap-2">{right}</div>
    </div>
  );
}

// useCount runs a number up to its value, so a figure arrives rather than appears.
function useCount(value: number, ms = 700) {
  const [shown, setShown] = useState(value);
  const from = useRef(0);
  useEffect(() => {
    const start = performance.now(), begin = from.current;
    let frame = 0;
    const tick = (now: number) => {
      const t = Math.min(1, (now - start) / ms), eased = 1 - Math.pow(1 - t, 3);
      const next = begin + (value - begin) * eased;
      from.current = next;
      setShown(next);
      if (t < 1) frame = requestAnimationFrame(tick);
    };
    frame = requestAnimationFrame(tick);
    return () => cancelAnimationFrame(frame);
  }, [value, ms]);
  return shown;
}

export function Figure({ value, digits = 0, unit, className }: { value: number; digits?: number; unit?: string; className?: string }) {
  const shown = useCount(value);
  return <span className={cx("num", className)}>{shown.toFixed(digits)}{unit && <span className="text-[0.5em] text-ash ml-1 tracking-normal">{unit}</span>}</span>;
}

export function Tip({ text, children }: { text: ReactNode; children: ReactNode }) {
  return (
    <Tooltip.Root delayDuration={80}>
      <Tooltip.Trigger asChild>{children}</Tooltip.Trigger>
      <Tooltip.Portal>
        <Tooltip.Content sideOffset={8} className="z-50 max-w-xs rounded-lg border border-rim bg-steel px-2.5 py-1.5 text-[12px] text-chalk shadow-2xl">
          {text}
        </Tooltip.Content>
      </Tooltip.Portal>
    </Tooltip.Root>
  );
}

export function Modal({ open, onClose, title, children }: { open: boolean; onClose: () => void; title: string; children: ReactNode }) {
  return (
    <Dialog.Root open={open} onOpenChange={(next) => !next && onClose()}>
      <Dialog.Portal>
        <Dialog.Overlay className="fixed inset-0 z-40 bg-black/70 backdrop-blur-sm" />
        <Dialog.Content aria-describedby={undefined} className="fixed left-1/2 top-[14vh] z-50 w-[min(560px,92vw)] -translate-x-1/2 panel bg-coal p-6 shadow-[0_40px_120px_-20px_rgba(0,0,0,0.9)] animate-rise">
          <div className="flex items-center mb-4">
            <Dialog.Title className="text-[17px] font-medium tracking-tight">{title}</Dialog.Title>
            <Dialog.Close className="ml-auto text-smoke hover:text-chalk"><X size={16} /></Dialog.Close>
          </div>
          {children}
        </Dialog.Content>
      </Dialog.Portal>
    </Dialog.Root>
  );
}

export function Field(props: React.InputHTMLAttributes<HTMLInputElement>) {
  return <input {...props} className={cx("h-9 w-full rounded-lg border border-edge bg-white/[0.03] px-3 text-[13.5px] placeholder:text-smoke outline-none transition focus:border-white/40 focus:bg-white/[0.05]", props.className)} />;
}

export const Kbd = ({ children }: { children: ReactNode }) => <kbd className="rounded border border-rim bg-white/5 px-1.5 text-[11px] font-mono text-ash">{children}</kbd>;
export const Empty = ({ children }: { children: ReactNode }) => <p className="px-5 py-8 text-center text-smoke text-[13px]">{children}</p>;
