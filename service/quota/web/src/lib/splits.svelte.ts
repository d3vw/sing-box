// The outbound tab's split groups: how the member's traffic splits today
// by the groups the server names (AI, YouTube, ...), and where each went
// out. Read from /outbound/splits every few seconds while the tab is open.

import { paths } from "./hugeicons";
import type { IconName } from "./icons";
import { post } from "./state.svelte";

export interface SplitOutbound {
  tag: string;
  conns: number;
  /** The outbound is the member's own node. */
  node?: boolean;
}

export interface SplitGroup {
  /** "" is everything no group matched. */
  id: string;
  name?: string;
  icon?: string;
  upload: number;
  download: number;
  conns: number;
  active: number;
  outbounds: SplitOutbound[];
  hosts: string[];
  /** The server outbounds the member may pick for the group. */
  options?: string[];
  /** The pick: "" (absent) for the default, SERVER for the route rules even with a node, or one of options. */
  choice?: string;
}

/** The pick that keeps the server's routing for a group while a node is in use. */
export const SERVER = "@server";

export interface SplitLookup {
  host: string;
  group: string;
  outbounds: SplitOutbound[];
  choice?: string;
}

export const splits = $state<{ groups: SplitGroup[] | null; choosable: boolean; failed: boolean }>({ groups: null, choosable: false, failed: false });

function take(j: any) {
  splits.groups = Array.isArray(j.groups) ? j.groups : [];
  splits.choosable = !!j.choosable;
  splits.failed = false;
}

let busy = false;
export async function loadSplits() {
  if (busy) return;
  busy = true;
  try {
    const res = await fetch("/outbound/splits", { cache: "no-store", headers: { Accept: "application/json" } });
    if (!res.ok) throw new Error(res.statusText);
    take(await res.json());
  } catch {
    splits.failed = true;
  } finally {
    busy = false;
  }
}

/** Follows the splits every 5 seconds while the page is in view; returns the stop for $effect. */
export function followSplits() {
  loadSplits();
  const timer = setInterval(() => {
    if (!document.hidden) loadSplits();
  }, 5000);
  const onVisible = () => {
    if (!document.hidden) loadSplits();
  };
  document.addEventListener("visibilitychange", onVisible);
  return () => {
    clearInterval(timer);
    document.removeEventListener("visibilitychange", onVisible);
  };
}

export async function lookupSplit(host: string): Promise<SplitLookup | { error: string }> {
  const res = await fetch("/outbound/splits/lookup?host=" + encodeURIComponent(host), { cache: "no-store", headers: { Accept: "application/json" } });
  const j = await res.json().catch(() => ({}));
  return res.ok ? j : { error: j.error || res.statusText };
}

/** Sends a group out where the member picked; the server closes the group's open connections. */
export async function chooseSplit(group: string, choice: string): Promise<string | null> {
  const r = await post("/outbound/splits/choose", new URLSearchParams({ group, choice }));
  if (!r.ok) return r.j.error || "";
  take(r.j);
  return null;
}

/** A group's icon: the one its icon option names, else a generic one. */
export function groupIcon(g: SplitGroup): IconName {
  if (g.id === "") return "globe";
  return g.icon && g.icon in paths ? (g.icon as IconName) : "layers";
}
