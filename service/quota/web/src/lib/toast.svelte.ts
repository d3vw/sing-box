// Toasts: at most three at a time, newest on top, each gone after a while.
// While the pointer is over them none goes away.

export interface Toast {
  id: number;
  tone?: "ok" | "err";
  title: string;
  body?: string;
  action?: { label: string; run: () => void };
}

let next = 0;

export const toasts = $state<Toast[]>([]);

/** Per toast, the time it has left and when that was last counted from. */
const clocks = new Map<number, { left: number; from: number; timer: number }>();
let held = false;

function run(id: number, left: number) {
  clocks.set(id, { left, from: Date.now(), timer: window.setTimeout(() => dismiss(id), left) });
}

export function dismiss(id: number) {
  clearTimeout(clocks.get(id)?.timer);
  clocks.delete(id);
  const i = toasts.findIndex((x) => x.id === id);
  if (i >= 0) toasts.splice(i, 1);
  if (!toasts.length) held = false;
}

/** Stops the toasts' clocks, or lets them run on. */
export function hold(on: boolean) {
  if (on === held) return;
  held = on;
  for (const [id, c] of clocks) {
    if (on) {
      clearTimeout(c.timer);
      c.left -= Date.now() - c.from;
    } else run(id, Math.max(1000, c.left));
  }
}

export function toast(o: Omit<Toast, "id">) {
  const id = ++next;
  toasts.unshift({ ...o, id });
  while (toasts.length > 3) dismiss(toasts[3].id);
  const left = o.tone === "err" ? 7000 : 4000;
  if (held) clocks.set(id, { left, from: 0, timer: 0 });
  else run(id, left);
}
