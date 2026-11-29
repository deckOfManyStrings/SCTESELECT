// Small formatting helpers. Pure functions; unit-tested.

/** 61.5 -> "1:01", 3725 -> "1:02:05", 0.4 -> "0:00". Negative clamps to 0. */
export function formatDuration(seconds: number): string {
  const s = Math.max(0, Math.round(seconds));
  const h = Math.floor(s / 3600);
  const m = Math.floor((s % 3600) / 60);
  const sec = s % 60;
  const pad = (n: number) => String(n).padStart(2, "0");
  return h > 0 ? `${h}:${pad(m)}:${pad(sec)}` : `${m}:${pad(sec)}`;
}

/** "12s ago", "4 min ago", "2 h ago", "3 days ago"; "just now" under 2 s. */
export function formatAgo(from: Date, now: Date): string {
  const s = Math.round((now.getTime() - from.getTime()) / 1000);
  if (s < 2) return "just now";
  if (s < 60) return `${s}s ago`;
  const m = Math.floor(s / 60);
  if (m < 60) return `${m} min ago`;
  const h = Math.floor(m / 60);
  if (h < 48) return `${h} h ago`;
  return `${Math.floor(h / 24)} days ago`;
}

/** Local wall-clock time, 24 h: "13:41:00". */
export function formatClock(d: Date, opts: { seconds?: boolean } = {}): string {
  return d.toLocaleTimeString(undefined, {
    hour: "2-digit",
    minute: "2-digit",
    second: opts.seconds === false ? undefined : "2-digit",
    hour12: false,
  });
}

/** Signed seconds: "in 3.6 s" / "3.6 s ago". */
export function formatLead(seconds: number): string {
  const v = Math.abs(seconds).toFixed(1);
  return seconds >= 0 ? `in ${v} s` : `${v} s ago`;
}

/** "fc3025…" -> "fc 30 25 …" grouped by byte, 16 bytes per line. */
export function hexLines(hex: string, perLine = 16): string[] {
  const bytes = hex.match(/.{1,2}/g) ?? [];
  const lines: string[] = [];
  for (let i = 0; i < bytes.length; i += perLine) lines.push(bytes.slice(i, i + perLine).join(" "));
  return lines;
}

/** 4.0012 -> "4.0", null -> "—". */
export function formatMbps(v: number | null | undefined): string {
  return v == null || Number.isNaN(v) ? "—" : v.toFixed(1);
}
