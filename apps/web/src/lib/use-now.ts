"use client";

import { useSyncExternalStore } from "react";

// One shared 1-second clock for every component that shows relative times.
// Returns null during server rendering and hydration, so time-dependent
// text is only drawn in the browser (no hydration mismatch across time zones).

let now = Date.now();
const listeners = new Set<() => void>();
let timer: ReturnType<typeof setInterval> | undefined;

function subscribe(cb: () => void) {
  listeners.add(cb);
  if (!timer) {
    now = Date.now();
    timer = setInterval(() => {
      now = Date.now();
      for (const l of listeners) l();
    }, 1000);
  }
  return () => {
    listeners.delete(cb);
    if (listeners.size === 0 && timer) {
      clearInterval(timer);
      timer = undefined;
    }
  };
}

export function useNow(): Date | null {
  const t = useSyncExternalStore(subscribe, () => now, () => 0);
  return t === 0 ? null : new Date(t);
}
