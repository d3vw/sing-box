<script lang="ts">
  // The connections tab: how the line is doing right now. The network
  // quality test on top, then the title with a summary line, the top
  // destinations as one share bar with a legend (a click filters by it),
  // the filters, and the table, refreshed every second. The table scrolls
  // with the page, its head sticking to the top; 50 rows at a time. On a
  // phone the legend is a row of chips and each connection a two-line card.
  import { onDestroy } from "svelte";
  import type { ConnRecord } from "../lib/types";
  import { age, conns, fmtBytes } from "../lib/conns.svelte";
  import { NetQuality } from "../lib/nq.svelte";
  import { post, reduced, tr } from "../lib/state.svelte";
  import { toast } from "../lib/toast.svelte";
  import { ask } from "../lib/ask.svelte";
  import { ico, XIcon } from "../lib/icons";
  import NqPanel from "./NqPanel.svelte";
  import Seg from "./Seg.svelte";

  let { initial, nqKey }: { initial: { active: number; closed: number }; nqKey: string | null } = $props();
  const t = $derived(tr());
  const PAGE = 50, TOP = 6;
  // The share bar's parts: the accent from strong to faint, the most first.
  const MIX = [100, 76, 58, 43, 31, 22];
  const shareColor = (i: number) => `background:color-mix(in oklab,var(--accent) ${MIX[i] ?? 22}%,var(--zone2))`;

  // svelte-ignore state_referenced_locally
  const nq = nqKey ? new NetQuality(nqKey) : null;
  onDestroy(() => nq?.destroy());

  type SortKey = "host" | "upload" | "download" | "time";
  let tab = $state<"active" | "closed">("active");
  let net = $state<"" | "tcp" | "udp">("");
  let sort = $state<{ k: SortKey; d: "asc" | "desc" }>({ k: "time", d: "desc" });
  let q = $state("");
  let limit = $state(PAGE);
  let hot = $state<string | null>(null);
  // id → delay before that row slides away. `wiping` is "close all": rows fade
  // in place and the table eases shorter afterwards, instead of collapsing a row at a time.
  const leaving = $state<Record<string, number>>({});
  let wiping = $state(false);
  // Closed by us; hidden once the animation ends, until the snapshot drops them.
  const dismissed = $state<Record<string, boolean>>({});
  // While the pointer is over the table, row order stays put so a click lands.
  let hold = $state<{ key: string; ids: string[] } | null>(null);
  const fading = $state<Record<string, number>>({});
  let flip = $state(0);
  let layout = $state(0);
  let rowsEl = $state<HTMLElement>();
  let tableEl = $state<HTMLElement>();
  let releaseTimer = 0;
  const pending: number[] = [];
  // Active ↔ closed swaps the whole list: the share bar unrolls from one
  // side and the legend and rows slide in one after another from that side,
  // from the right going to closed, from the left coming back. Switching the
  // protocol picks within the same list instead: the bar's parts grow and
  // shrink to their new widths.
  let dir = $state<"fwd" | "back">("back");
  let entering = $state(false);
  let enterTimer = 0;
  function pickTab(v: "active" | "closed") {
    if (v === tab) return;
    dir = v === "closed" ? "fwd" : "back";
    tab = v;
    entering = true;
    clearTimeout(enterTimer);
    enterTimer = setTimeout(() => (entering = false), 900);
  }
  onDestroy(() => clearTimeout(enterTimer));

  const snap = $derived(conns.snap);
  const kept = $derived(snap?.closed ? snap.closed.length : 0);
  const when = (c: ConnRecord) => (c.active ? c.created_at : c.closed_at || 0);
  /** The port from dest ("1.2.3.4:443", "[::1]:443"). */
  const port = (c: ConnRecord) => /:(\d+)$/.exec(c.dest)?.[1] ?? "";
  const picked = $derived.by(() => {
    const src = snap ? (tab === "active" ? snap.active : snap.closed) || [] : [];
    const base = net ? src.filter((c) => c.network === net) : src;
    const f = q.trim().toLowerCase();
    const shown = f ? base.filter((c) => [c.host, c.dest, c.protocol, c.network, c.outbound, c.rule, c.group].join(" ").toLowerCase().includes(f)) : base.slice();
    const k = sort.k, dir = sort.d === "asc" ? 1 : -1;
    const val = (c: ConnRecord) => (k === "host" ? c.host : k === "time" ? when(c) : c[k]);
    shown.sort((a, b) => {
      const x = val(a), y = val(b);
      if (x < y) return -dir;
      if (x > y) return dir;
      return +b.id - +a.id;
    });
    return { src, base, shown, f };
  });
  const holdKey = $derived(`${tab}|${net}|${q}|${sort.k}|${sort.d}`);
  // A new filter or sort re-pins whatever is on screen now.
  $effect(() => {
    const key = holdKey;
    const ids = picked.shown.slice(0, limit).map((c) => c.id);
    if (hold && hold.key !== key) hold = { key, ids };
  });
  $effect(() => {
    const active = new Set((snap?.active || []).map((c) => c.id));
    for (const id of Object.keys(dismissed)) if (!active.has(id)) delete dismissed[id];
  });
  // Pinned: closed rows stay where they were and dim; new ones append.
  const pageRows = $derived.by(() => {
    const shown = picked.shown.filter((c) => !dismissed[c.id]);
    if (!hold || hold.key !== holdKey) return shown.slice(0, limit);
    const live = new Map(shown.map((c) => [c.id, c]));
    const ended = tab === "active" ? new Map((snap?.closed || []).filter((c) => !dismissed[c.id]).map((c) => [c.id, c])) : null;
    const held = new Set(hold.ids);
    const out: ConnRecord[] = [];
    for (const id of hold.ids) {
      const c = live.get(id) ?? ended?.get(id);
      if (c) out.push(c);
    }
    for (const c of shown) {
      if (out.length >= Math.max(limit, hold.ids.length)) break;
      if (!held.has(c.id)) out.push(c);
    }
    return out;
  });
  const items = $derived(pageRows);
  // A new batch (active ↔ closed, or the protocol) starts from the top.
  $effect(() => {
    void tab, net;
    limit = PAGE;
    hot = null;
  });

  // The top destinations sum the list (not the search) by host.
  const top = $derived.by(() => {
    const by = new Map<string, { host: string; n: number; b: number }>();
    for (const c of picked.base) {
      const g = by.get(c.host) ?? { host: c.host, n: 0, b: 0 };
      g.n++;
      g.b += c.upload + c.download;
      by.set(c.host, g);
    }
    const all = [...by.values()].sort((a, b) => b.b - a.b || b.n - a.n);
    const list = all.slice(0, TOP);
    const total = all.reduce((a, x) => a + x.b, 0);
    return { list, total, rest: { b: total - list.reduce((a, x) => a + x.b, 0), n: all.length - list.length } };
  });
  const pct = (b: number) => {
    const v = top.total ? (b / top.total) * 100 : 0;
    return (v >= 10 ? Math.round(v) : v.toFixed(1)) + "%";
  };
  const pick = (host: string) => (q = picked.f === host.toLowerCase() ? "" : host);
  // Pointing at a destination lights it up in both the bar and the legend.
  const dim = (host: string | null) => {
    const focus = hot !== null ? hot.toLowerCase() : top.list.some((x) => x.host.toLowerCase() === picked.f) ? picked.f : null;
    return focus !== null && focus !== host?.toLowerCase();
  };

  function sortBy(k: SortKey) {
    sort = sort.k === k ? { k, d: sort.d === "asc" ? "desc" : "asc" } : { k, d: k === "host" ? "asc" : "desc" };
  }
  const ariaSort = (k: SortKey) => (sort.k === k ? (sort.d === "asc" ? "ascending" : "descending") : "none");

  function pin(e: PointerEvent) {
    if (e.pointerType !== "mouse" || matchMedia("(max-width:767px)").matches) return;
    clearTimeout(releaseTimer);
    releaseTimer = 0;
    for (const id of Object.keys(fading)) delete fading[id];
    hold = { key: holdKey, ids: pageRows.map((c) => c.id) };
  }
  // Leaving the table: dimmed (already closed) rows wipe away, then the rest slide to their real order.
  function release() {
    if (!hold || releaseTimer) return;
    const out = pageRows.filter((c) => tab === "active" && !c.active);
    const done = () => {
      releaseTimer = 0;
      for (const id of Object.keys(fading)) delete fading[id];
      flip += 1;
      hold = null;
    };
    if (!out.length || reduced) {
      done();
      return;
    }
    out.forEach((c, i) => (fading[c.id] = Math.min(i, 6) * 40));
    releaseTimer = window.setTimeout(done, Math.min(out.length - 1, 6) * 40 + 300);
  }
  onDestroy(() => {
    clearTimeout(releaseTimer);
    pending.forEach(clearTimeout);
  });

  async function closeConns(body: string, many: boolean) {
    try {
      const r = await post("/connections/close", body);
      if (!r.ok) {
        toast({ tone: "err", title: t.requestFailed, body: r.j.error });
        return;
      }
      if (many) toast({ tone: "ok", title: t.toastConnClosed(r.j.closed || 0) });
    } catch {
      toast({ tone: "err", title: t.requestFailed });
    }
  }
  const filtered = $derived(!!picked.f || !!net);
  // Filtered down, the button closes only what is shown.
  // Rows on screen stagger out; the close request goes after the motion, so the row is still here to animate.
  function disconnect(ids: string[], all: boolean) {
    const todo = ids.filter((id) => leaving[id] == null && !dismissed[id]);
    if (!todo.length) return;
    const finish = () => {
      for (const id of todo) {
        dismissed[id] = true;
        delete leaving[id];
      }
      if (hold) hold = { key: hold.key, ids: hold.ids.filter((id) => !todo.includes(id)) };
      wiping = false;
      layout += 1;
      if (all) closeConns("all=true", true);
      else {
        for (const id of todo) closeConns("id=" + encodeURIComponent(id), false);
        if (todo.length > 1) toast({ tone: "ok", title: t.toastConnClosed(todo.length) });
      }
    };
    if (reduced) {
      finish();
      return;
    }
    const STEP = 48;
    const delays: Record<string, number> = {};
    const below: string[] = [];
    let seen = 0;
    const wanted = new Set(todo);
    for (const c of pageRows) {
      if (!wanted.has(c.id)) continue;
      const box = rowsEl?.querySelector(`[data-conn="${CSS.escape(c.id)}"]`)?.getBoundingClientRect();
      if (!box || box.bottom < 0) delays[c.id] = 0;
      else if (box.top < innerHeight && seen < 14) delays[c.id] = seen++ * STEP;
      else below.push(c.id);
    }
    const tail = Math.min(STEP, 200 / Math.max(1, below.length));
    below.forEach((id, i) => (delays[id] = Math.round(seen * STEP + i * tail)));
    const last = Math.max(0, ...Object.values(delays));
    if (all) wiping = true;
    Object.assign(leaving, delays);
    pending.push(window.setTimeout(finish, last + (all ? 200 : 520)));
  }
  async function closeShown() {
    if (!(await ask({ title: t.cxCloseAllConfirm, ok: t.cxCloseAll, danger: true }))) return;
    const some = filtered && picked.shown.length < picked.src.length;
    disconnect(picked.shown.map((c) => c.id), !some);
  }
  // Rows that stay slide to their new place when the sort changes, or when a pin lets go.
  let tops = new Map<string, number>();
  let seenOrder = "";
  const EASE = "cubic-bezier(.2,.7,.2,1)";
  $effect(() => {
    const order = `${net}|${sort.k}|${sort.d}|${flip}`;
    void pageRows;
    const el = rowsEl;
    if (!el) return;
    const play = seenOrder !== "" && seenOrder !== order && !reduced && !entering;
    seenOrder = order;
    const next = new Map<string, number>();
    let fresh = 0;
    el.querySelectorAll<HTMLElement>("[data-conn]").forEach((row) => {
      const id = row.getAttribute("data-conn") || "";
      const top = row.offsetTop;
      next.set(id, top);
      if (!play || row.classList.contains("leave") || row.classList.contains("wipe")) return;
      const from = tops.get(id);
      if (from === undefined) {
        row.animate([{ opacity: 0, translate: "0 10px" }, { opacity: 1, translate: "0 0" }], { duration: 320, delay: 140 + Math.min(fresh++, 10) * 24, easing: EASE, fill: "backwards" });
        return;
      }
      const dy = from - top;
      if (Math.abs(dy) < 1) return;
      const far = Math.abs(dy) > 160;
      row.animate(
        [{ translate: `0 ${far ? Math.sign(dy) * 14 : dy}px`, opacity: far ? 0 : 1 }, { translate: "0 0", opacity: 1 }],
        { duration: far ? 280 : 360, easing: EASE },
      );
    });
    tops = next;
  });
  // The table eases to its new height instead of jumping when a batch of rows leaves.
  let seenH = 0;
  let primed = false;
  $effect(() => {
    void layout; void tab; void net; void sort.k; void sort.d; void flip; void limit;
    const el = tableEl;
    if (!el) return;
    const to = el.offsetHeight;
    const from = seenH;
    if (primed && from && Math.abs(from - to) >= 2 && !reduced && el.animate) {
      el.animate([{ height: from + "px", overflow: "hidden" }, { height: to + "px", overflow: "hidden" }], {
        duration: Math.min(420, 220 + Math.abs(from - to) * 0.35),
        easing: "cubic-bezier(.3,.7,.2,1)",
      });
    }
    primed = true;
    seenH = to;
  });
  /** The rule column keeps just the inbound's name for inbound=[name]. */
  const ruleLabel = (r: string) => /^inbound=\[(.*)\]$/.exec(r)?.[1] ?? r;
  const timeText = (c: ConnRecord) => (c.active ? t.cxFor(t.cxDur(age(c.created_at))) : t.cxAgo(t.cxDur(age(c.closed_at || 0))));
</script>

{#snippet sortHead(k: SortKey, label: string, right = false)}
  <button type="button" class:r={right} data-dir={sort.k === k ? sort.d : undefined} onclick={() => sortBy(k)}>
    <span>{label}</span>{@html ico(sort.k === k && sort.d === "asc" ? "up" : "down", 13, 1.6)}
  </button>
{/snippet}

{#snippet sum(label: string, value: string | number, icon: "up" | "down" | null, title = "", wide = false)}
  <span class="cx-sum" {title}>{#if icon}{@html ico(icon, 13, 1.6)}{/if}{label}<b class:wide data-ui-number>{value}</b></span>
{/snippet}

<section class="cxv" id="cx">
  {#if nq}<NqPanel {nq} />{/if}
  <div class="cxv-hd">
    <div class="cxv-ttl"><h2>{t.cxTitle}</h2></div>
    <p class="cxv-sums">
      {@render sum(t.cxClosedTotal, snap ? snap.closed_total : initial.closed, null, "", true)}
      {@render sum(t.cxUpShort, snap ? fmtBytes(snap.upload) : "–", "up", t.cxUp)}
      {@render sum(t.cxDownShort, snap ? fmtBytes(snap.download) : "–", "down", t.cxDown)}
      <span class="cx-live" class:on={conns.online} id="cx-live"><i></i><span>{conns.online ? t.cxLive : t.cxOffline}</span></span>
    </p>
  </div>

  <section class="cx-top" aria-labelledby="cx-top-h">
    <h3 id="cx-top-h">{@html ico("target", 14, 1.5)}{t.cxTop}</h3>
    {#key tab}
      <div class="cx-share {dir}" aria-hidden="true">
        {#each top.list as x, i (x.host)}
          <!-- svelte-ignore a11y_click_events_have_key_events, a11y_no_static_element_interactions -->
          <div class:dim={dim(x.host)} title="{x.host} · {fmtBytes(x.b)}" style="flex-grow:{Math.max(x.b, 1)};{shareColor(i)}"
            onclick={() => pick(x.host)} onpointerenter={() => (hot = x.host)} onpointerleave={() => (hot = null)}></div>
        {:else}
          <div class="empty"></div>
        {/each}
        {#if top.rest.b > 0}<div class="rest" class:dim={dim(null)} style="flex-grow:{top.rest.b}"></div>{/if}
      </div>
      <ul class="cx-legend {dir}">
        {#each top.list as x, i (x.host)}
          {@const on = picked.f === x.host.toLowerCase()}
          <li style:animation-delay="{i * 40}ms">
            <button type="button" class:on class:dim={dim(x.host)} aria-pressed={on} title={x.host} onclick={() => pick(x.host)}
              onpointerenter={() => (hot = x.host)} onpointerleave={() => (hot = null)} onfocus={() => (hot = x.host)} onblur={() => (hot = null)}>
              <span class="h"><i style={shareColor(i)}></i><b>{x.host}</b></span>
              <span class="v"><span>{fmtBytes(x.b)}</span> · {pct(x.b)}</span>
            </button>
          </li>
        {:else}
          <li class="none">{t.cxNone}</li>
        {/each}
        {#if top.rest.b > 0}
          <li class="rest" class:dim={dim(null)} style:animation-delay="{top.list.length * 40}ms">
            <span class="h"><i></i><span>{t.cxTopOther(top.rest.n)}</span></span>
            <span class="v">{fmtBytes(top.rest.b)} · {pct(top.rest.b)}</span>
          </li>
        {/if}
      </ul>
    {/key}
  </section>

  <div class="cxv-bar">
    <Seg id="cx-tabs" value={tab}
      options={[{ v: "active", label: t.cxTabActive(snap ? snap.active_count : initial.active) }, { v: "closed", label: t.cxTabClosed(snap ? kept : "") }]}
      onpick={pickTab} />
    <Seg id="cx-net" value={net} options={[{ v: "", label: t.cxNetAll }, { v: "tcp", label: "TCP" }, { v: "udp", label: "UDP" }]} onpick={(v) => (net = v)} />
    <div class="cx-qw">
      {@html ico("search", 16, 1.5, "cx-qi")}
      <input class="cx-q" id="cx-q" type="search" placeholder={t.cxSearch} aria-label={t.cxSearch} autocomplete="off" spellcheck="false" data-1p-ignore bind:value={q} />
      {#if q}<button type="button" class="cx-qx" aria-label={t.cxClearFilter} title={t.cxClearFilter} onclick={() => (q = "")}>{@html XIcon}</button>{/if}
    </div>
    <!-- Kept on the closed list too, only disabled, so the toolbar doesn't jump. -->
    <button type="button" class="btn-sec cx-all" id="cx-all" disabled={tab !== "active" || !picked.shown.length || Object.keys(leaving).length > 0} onclick={closeShown}>
      {@html ico("unlink", 15, 1.5)}{tab === "active" && filtered && picked.shown.length < picked.src.length ? t.cxCloseShown(picked.shown.length) : t.cxCloseAll}
    </button>
  </div>

  <div class="cx-tbl" bind:this={tableEl}>
    <div class="cx-tr cx-th" id="cx-th">
      <span class="cx-h" aria-sort={ariaSort("host")}>{@render sortHead("host", t.cxColHost)}</span>
      <span class="cx-p">{t.cxColProto}</span>
      <span class="cx-o">{t.cxColOut}</span>
      <span class="cx-u" aria-sort={ariaSort("upload")}>{@render sortHead("upload", t.cxColUp, true)}</span>
      <span class="cx-d" aria-sort={ariaSort("download")}>{@render sortHead("download", t.cxColDown, true)}</span>
      <span class="cx-t" aria-sort={ariaSort("time")}>{@render sortHead("time", t.cxColTime, true)}</span>
      <span></span>
    </div>
    {#key tab}
      <div class="cx-rows {dir}" class:entering id="cx-list" role="list" bind:this={rowsEl} onpointerenter={pin} onpointerleave={release}>
        {#each items as c, i (c.id)}
          {@const delay = leaving[c.id]}
          {@const fade = fading[c.id]}
          <div class="cx-tr" class:leave={delay != null && !wiping} class:wipe={(delay != null && wiping) || fade != null} class:gone={tab === "active" && !c.active && delay == null && fade == null} role="listitem" data-conn={c.id} style:animation-delay={delay != null ? `${delay}ms` : fade != null ? `${fade}ms` : entering ? `${Math.min(i, 14) * 26}ms` : undefined}>
            <span class="cx-h" title={c.host + (port(c) ? ":" + port(c) : "")}><b>{c.host}</b>{#if port(c)}<small>:{port(c)}</small>{/if}</span>
            <span class="cx-p"><span class="chip-p">{c.network}</span>{#if c.protocol}<span class="chip-p">{c.protocol}</span>{/if}</span>
            <span class="cx-o" title={(c.outbound || "–") + (c.rule ? " · " + c.rule : "")}><span>{c.outbound || "–"}</span>{#if c.rule} · {ruleLabel(c.rule)}{/if}</span>
            <span class="cx-u">{@html ico("up", 12, 1.6)}{fmtBytes(c.upload)}</span>
            <span class="cx-d">{@html ico("down", 12, 1.6)}{fmtBytes(c.download)}</span>
            <span class="cx-t">{timeText(c)}</span>
            {#if c.active}
              <button type="button" class="cx-x" aria-label="{t.cxClose} {c.host}" title={t.cxClose} disabled={delay != null}
                onclick={() => disconnect([c.id], false)}>{@html XIcon}</button>
            {:else}<span class="cx-x"></span>{/if}
          </div>
        {/each}
        {#if !items.length}<div class="cx-empty">{picked.f || net ? t.cxNoMatch : tab === "active" ? t.cxEmptyActive : t.cxEmptyClosed}</div>{/if}
      </div>
    {/key}
  </div>
  <div class="cx-foot">
    <span id="cx-count">{snap ? (picked.shown.length > limit ? t.cxShowing(limit, picked.shown.length) : t.cxShown(picked.shown.length, picked.base.length)) : ""}</span>
    {#if picked.shown.length > limit}
      <button type="button" class="btn-sec cx-more" onclick={() => (limit += PAGE)}>{t.cxShowMore(Math.min(PAGE, picked.shown.length - limit))}</button>
    {:else if tab === "closed" && snap && snap.closed_total > kept}
      <span id="cx-more">{t.cxKept(kept)}</span>
    {/if}
  </div>
</section>
