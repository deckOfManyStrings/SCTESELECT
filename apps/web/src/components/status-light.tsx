import type { StatusKey } from "@/lib/status";

const STYLE: Record<StatusKey, { dot: string; pill: string }> = {
  live: { dot: "var(--positive)", pill: "bg-[var(--pill-positive-bg)] text-[var(--pill-positive-ink)]" },
  "no-input": { dot: "var(--warning)", pill: "bg-[var(--pill-warning-bg)] text-[var(--pill-warning-ink)]" },
  offline: { dot: "var(--negative)", pill: "bg-[var(--pill-negative-bg)] text-[var(--pill-negative-ink)]" },
  "no-agent": { dot: "var(--muted)", pill: "bg-[var(--pill-neutral-bg)] text-[var(--pill-neutral-ink)]" },
  disabled: { dot: "var(--muted)", pill: "bg-[var(--pill-neutral-bg)] text-[var(--pill-neutral-ink)]" },
};

/** The tally light: a dot and a short word, never colour alone. */
export function StatusLight({ status, label }: { status: StatusKey | null; label: string }) {
  const s = status ? STYLE[status] : STYLE["no-agent"];
  return (
    <span className={`inline-flex h-6 items-center gap-1.5 rounded-full px-2.5 text-[12px] font-medium ${s.pill}`}>
      <span aria-hidden="true" className="h-1.5 w-1.5 rounded-full" style={{ background: s.dot }} />
      {label}
    </span>
  );
}
