import { flushSync } from "svelte";
import { dicts, type Dict, type Lang } from "./i18n";
import type { PageData } from "./types";
import { particleSwap } from "./textParticles";

export function load(key: string): string | null {
  try {
    return localStorage.getItem(key);
  } catch {
    return null;
  }
}

export function store(key: string, value: string) {
  try {
    localStorage.setItem(key, value);
  } catch {}
}

const root = document.documentElement;

export const reduced = matchMedia("(prefers-reduced-motion: reduce)").matches;

export type Theme = "light" | "dark";
export type View = "main" | "ob" | "cx" | "us";

// The head script in index.html has already set the theme and language on
// <html> before the first paint; the app takes over from there.
export const ui = $state({
  /** The language switch's value; the text follows a moment later (textLang). */
  lang: (load("quota-language") === "en" ? "en" : "zh") as Lang,
  /** The language the page's text is in. */
  textLang: (load("quota-language") === "en" ? "en" : "zh") as Lang,
  theme: (root.dataset.theme === "dark" ? "dark" : "light") as Theme,
  view: "main" as View,
  /** Ticks every 30 seconds for the "updated n min ago" lines. */
  now: Date.now(),
});

/** The dictionary for the language in use; read it inside markup or $derived. */
export function tr(): Dict {
  return dicts[ui.textLang];
}

function showLang(lang: Lang) {
  flushSync(() => {
    ui.textLang = lang;
  });
  root.lang = lang === "zh" ? "zh-CN" : "en";
}

/**
 * Switches the language: the text on screen breaks into particles that
 * scatter, and the new text gathers from them, in a ripple from the switch
 * (lib/textParticles.ts).
 */
export function setLang(lang: Lang) {
  const prev = ui.textLang;
  ui.lang = lang;
  store("quota-language", lang);
  // Let the switch's indicator start sliding (once the next frame is drawn)
  // before measuring and sampling the text, so the press answers at once.
  requestAnimationFrame(() => setTimeout(() => particleSwap(() => showLang(lang), () => showLang(prev))));
}

/** The phone browser's bar takes the page's color, whatever the system's theme. */
function paintBar() {
  const color = getComputedStyle(root).getPropertyValue("--page").trim();
  for (const m of document.querySelectorAll<HTMLMetaElement>("meta[name=theme-color]")) m.content = color;
}

/** Switches the theme, revealed as a circle growing from the button pressed. */
export function setTheme(theme: Theme, from: HTMLElement) {
  const apply = () => {
    root.dataset.theme = theme;
    paintBar();
    store("quota-theme", theme);
    flushSync(() => {
      ui.theme = theme;
    });
  };
  if (!document.startViewTransition || reduced) {
    apply();
    return;
  }
  const r = from.getBoundingClientRect();
  const x = r.left + r.width / 2;
  const y = r.top + r.height / 2;
  const radius = Math.hypot(Math.max(x, innerWidth - x), Math.max(y, innerHeight - y));
  document.startViewTransition(apply).ready.then(() => {
    root.animate(
      { clipPath: [`circle(0px at ${x}px ${y}px)`, `circle(${radius}px at ${x}px ${y}px)`] },
      { duration: 300, easing: "cubic-bezier(.4,0,.2,1)", pseudoElement: "::view-transition-new(root)" },
    );
  });
}

// The page data: inlined by the portal for the first paint, then refreshed
// every minute without reloading the page.
function inlined(): PageData | null {
  try {
    const data = JSON.parse(document.getElementById("qd")?.textContent || "null");
    return data && typeof data === "object" ? data : null;
  } catch {
    return null;
  }
}

export const page = $state({
  data: inlined(),
  loadedAt: Date.now(),
  refreshing: false,
  stale: false,
});

export async function refresh() {
  if (page.refreshing) return;
  page.refreshing = true;
  try {
    const res = await fetch("/quota/api/page", { cache: "no-store", headers: { Accept: "application/json" } });
    if (!res.ok) throw new Error(res.statusText);
    page.data = await res.json();
    page.loadedAt = Date.now();
    page.stale = false;
  } catch {
    page.stale = true;
  } finally {
    page.refreshing = false;
  }
}

/** Posts a form the way the portal's JSON endpoints take it. */
export async function post(url: string, body: URLSearchParams | string): Promise<{ ok: boolean; j: any }> {
  const res = await fetch(url, {
    method: "POST",
    body,
    headers: { Accept: "application/json", "Content-Type": "application/x-www-form-urlencoded" },
  });
  try {
    return { ok: res.ok, j: await res.json() };
  } catch {
    return { ok: false, j: {} };
  }
}

export function clamp(v: number, lo: number, hi: number) {
  return Math.min(hi, Math.max(lo, v));
}

export function isMouse(e: PointerEvent) {
  return e.pointerType === "mouse";
}

const hh = (h: number) => (h < 10 ? "0" : "") + h + ":00";
export const slotStart = (s: number) => (s * 2 + 23) % 24;
export const slotRange = (s: number) => {
  const h = slotStart(s);
  return hh(h) + "–" + hh((h + 2) % 24);
};

/**
 * Calls close on a pointerdown outside box or on Escape while isOpen();
 * returns the cleanup for $effect.
 */
// Modal dialogs: closing plays the .out animation first (the length of
// DIALOG_OUT_MS in app.css), and opening again cancels a close under way.
const DIALOG_OUT_MS = 160;
const closing = new WeakMap<HTMLDialogElement, number>();
export function openDialog(d: HTMLDialogElement | undefined) {
  if (!d) return;
  clearTimeout(closing.get(d));
  closing.delete(d);
  d.classList.remove("out");
  if (!d.open) d.showModal();
}
export function closeDialog(d: HTMLDialogElement | undefined) {
  if (!d?.open || closing.has(d)) return;
  if (reduced) {
    d.close();
    return;
  }
  d.classList.add("out");
  closing.set(d, window.setTimeout(() => {
    closing.delete(d);
    d.classList.remove("out");
    d.close();
  }, DIALOG_OUT_MS));
}

export function dismissable(box: () => HTMLElement | undefined, isOpen: () => boolean, close: () => void) {
  const down = (e: PointerEvent) => {
    const b = box();
    if (isOpen() && b && !b.contains(e.target as Node)) close();
  };
  const key = (e: KeyboardEvent) => {
    if (e.key === "Escape" && isOpen()) close();
  };
  document.addEventListener("pointerdown", down);
  document.addEventListener("keydown", key);
  return () => {
    document.removeEventListener("pointerdown", down);
    document.removeEventListener("keydown", key);
  };
}
