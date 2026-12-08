<script lang="ts">
  // 我的分流: today's traffic by the server's split groups, a share bar and
  // one card per group with where it went out; a box asks which group a
  // host falls in. Where the server lets them, members pick a route per
  // group.
  import { chooseSplit, followSplits, groupIcon, loadSplits, lookupSplit, SERVER, splits, type SplitGroup, type SplitLookup } from "../lib/splits.svelte";
  import { toast } from "../lib/toast.svelte";
  import RoutePick, { type PickOption } from "./RoutePick.svelte";
  import { fmtBytes } from "../lib/conns.svelte";
  import { findNode, nodes } from "../lib/outbound.svelte";
  import { tick } from "svelte";
  import { flip } from "svelte/animate";
  import { fade } from "svelte/transition";
  import { clamp, dismissable, load, reduced, store, tr, ui } from "../lib/state.svelte";
  import { ico } from "../lib/icons";
  import Rich from "./Rich.svelte";

  const t = $derived(tr());
  $effect(() => {
    if (ui.view === "ob") return followSplits();
  });
  // Read once at startup too, so the tab has its cards when it is first opened.
  if (splits.groups === null) loadSplits();

  const groups = $derived(splits.groups ?? []);

  // The groups' colors: the accent from strong to faint in the order the
  // server names them, so a group keeps its color when it is moved; the
  // rest is gray.
  const MIX = [100, 76, 58, 43, 31, 22];
  const serverAt = $derived(new Map(groups.map((g, i) => [g.id, i])));
  const color = (g: SplitGroup) =>
    g.id === "" ? "var(--tick)" : `color-mix(in oklab,var(--accent) ${MIX[serverAt.get(g.id) ?? 0] ?? 22}%,var(--zone2))`;

  // The member's own order of the cards, kept in this browser; groups the
  // server adds later go at the end in its order.
  const ORDER_KEY = "quota-split-order";
  function savedOrder(): string[] {
    try {
      const v = JSON.parse(load(ORDER_KEY) ?? "[]");
      return Array.isArray(v) ? v.filter((x) => typeof x === "string") : [];
    } catch {
      return [];
    }
  }
  let order = $state(savedOrder());
  const rank = $derived(new Map(order.map((id, i) => [id, i])));
  const shown = $derived([...groups].sort((a, b) => (rank.get(a.id) ?? 1e9) - (rank.get(b.id) ?? 1e9)));
  function reorder(id: string, to: number) {
    const ids = shown.map((g) => g.id);
    const from = ids.indexOf(id);
    ids.splice(from, 1);
    ids.splice(to > from ? to - 1 : to, 0, id);
    order = ids;
    store(ORDER_KEY, JSON.stringify(ids));
  }

  // A spring that settles without a bounce (Motion's spring, 0.35s, bounce 0.1),
  // sampled for svelte's flip.
  const SETTLE = [0, 0.0827, 0.2515, 0.4328, 0.5933, 0.7215, 0.8172, 0.885, 0.9309, 0.9607, 0.9793, 0.9903, 0.9964, 0.9996, 1.001, 1, 1];
  function settle(p: number) {
    const x = p * (SETTLE.length - 1), i = Math.min(SETTLE.length - 2, Math.floor(x));
    return SETTLE[i] + (SETTLE[i + 1] - SETTLE[i]) * (x - i);
  }

  // Dragging a card by its grip: the card stays where it is and a line marks
  // where it would land; Escape cancels.
  let list = $state<HTMLUListElement>();
  let dragging = $state<string | null>(null);
  let mark = $state<{ x: number; y: number; w: number; h: number } | null>(null);
  let dropAt = -1;
  function dragStart(e: PointerEvent, id: string) {
    if (e.button !== 0) return;
    e.preventDefault();
    (e.currentTarget as HTMLElement).setPointerCapture(e.pointerId);
    dragging = id;
    hot = null;
    hostsOpen = null;
    dragMove(e);
  }
  function dragMove(e: PointerEvent) {
    if (!dragging || !list) return;
    const box = list.getBoundingClientRect();
    const rects = Array.from(list.querySelectorAll(":scope > .spg"), (el) => el.getBoundingClientRect());
    const cols = rects.filter((r) => Math.abs(r.top - rects[0].top) < 2).length;
    let at = 0, best = Infinity;
    rects.forEach((r, i) => {
      const dx = Math.max(r.left - e.clientX, 0, e.clientX - r.right);
      const dy = Math.max(r.top - e.clientY, 0, e.clientY - r.bottom);
      if (dx * dx + dy * dy < best) [best, at] = [dx * dx + dy * dy, i];
    });
    const r = rects[at];
    const after = cols > 1 ? e.clientX > r.left + r.width / 2 : e.clientY > r.top + r.height / 2;
    const from = shown.findIndex((g) => g.id === dragging);
    dropAt = at + (after ? 1 : 0);
    const half = parseFloat(getComputedStyle(list).columnGap) / 2 || 5;
    mark = dropAt === from || dropAt === from + 1 ? null
      : cols > 1 ? { x: (after ? r.right + half : r.left - half) - box.left - 1, y: r.top - box.top, w: 2, h: r.height }
      : { x: r.left - box.left, y: (after ? r.bottom + half : r.top - half) - box.top - 1, w: r.width, h: 2 };
  }
  function dragEnd(drop: boolean) {
    const id = dragging;
    const to = mark ? dropAt : -1;
    dragging = null;
    mark = null;
    if (drop && id && to >= 0) reorder(id, to);
  }
  $effect(() => {
    if (!dragging) return;
    const root = document.documentElement;
    root.classList.add("sp-dragging");
    const key = (e: KeyboardEvent) => {
      if (e.key === "Escape") dragEnd(false);
    };
    addEventListener("keydown", key);
    return () => {
      root.classList.remove("sp-dragging");
      removeEventListener("keydown", key);
    };
  });
  // From the keyboard, the arrow keys move the card one place.
  async function gripKey(e: KeyboardEvent, id: string) {
    const step = ({ ArrowLeft: -1, ArrowUp: -1, ArrowRight: 1, ArrowDown: 1 } as Record<string, number>)[e.key];
    if (!step) return;
    e.preventDefault();
    const from = shown.findIndex((g) => g.id === id);
    const to = clamp(from + step, 0, shown.length - 1);
    if (to === from) return;
    reorder(id, step > 0 ? to + 1 : to);
    await tick();
    list?.querySelector<HTMLElement>(`[data-grip="${CSS.escape(id)}"]`)?.focus();
  }
  const bytes = (g: SplitGroup) => g.upload + g.download;
  const sum = $derived(groups.reduce((a, g) => a + bytes(g), 0));
  const name = (g: SplitGroup) => (g.id === "" ? t.spOther : g.name || g.id);
  const pct = (b: number) => (sum ? Math.round((b / sum) * 100) : 0);
  const node = $derived(findNode(nodes.active));

  let hot = $state<string | null>(null);

  // The routes a member may pick for a group: the default (their node or
  // the server's rules), the server's rules past their node, and the
  // server outbounds the group offers.
  function picks(g: SplitGroup): PickOption[] {
    const list: PickOption[] = [{ value: "", label: node ? t.spDefNode(node.name) : t.spDefServer, sub: t.spDefSub }];
    if (node || g.choice === SERVER) list.push({ value: SERVER, label: t.spServer, sub: t.spServerSub });
    for (const o of g.options ?? []) list.push({ value: o, label: o, sub: t.spPickSub });
    return list;
  }
  const pickLabel = (c: string) => (c === SERVER ? t.spServer : c);
  let picking = $state<string | null>(null);
  async function pick(g: SplitGroup, choice: string) {
    picking = g.id;
    try {
      const err = await chooseSplit(g.id, choice);
      if (err !== null) toast({ tone: "err", title: t.spPickFail, body: err || t.requestFailed });
      else toast({ tone: "ok", title: choice ? t.spPicked(name(g), pickLabel(choice)) : t.spPickedDef(name(g)), body: t.spReconnect });
    } catch {
      toast({ tone: "err", title: t.spPickFail, body: t.requestFailed });
    } finally {
      picking = null;
    }
  }

  // The lookup box.
  let q = $state("");
  let asking = $state(false);
  let answer = $state<SplitLookup | null>(null);
  let bad = $state("");
  async function ask(e: SubmitEvent) {
    e.preventDefault();
    if (!q.trim() || asking) return;
    asking = true;
    bad = "";
    try {
      const r = await lookupSplit(q);
      if ("error" in r) {
        answer = null;
        bad = t.spLookupBad;
      } else {
        answer = r;
        hot = r.group;
      }
    } catch {
      bad = t.requestFailed;
    } finally {
      asking = false;
    }
  }
  // The one group whose hosts list is open. A mouse opens it on hover and
  // it closes when the mouse leaves, unless a click pinned it open.
  let hostsOpen = $state<string | null>(null);
  let hostsPinned = false;
  let hostsTimer: ReturnType<typeof setTimeout> | undefined;
  function hostsEnter(e: PointerEvent, id: string) {
    if (e.pointerType !== "mouse") return;
    clearTimeout(hostsTimer);
    if (hostsOpen !== id) {
      hostsOpen = id;
      hostsPinned = false;
    }
  }
  function hostsLeave(e: PointerEvent, id: string) {
    if (e.pointerType !== "mouse" || hostsPinned || hostsOpen !== id) return;
    hostsTimer = setTimeout(() => (hostsOpen = null), 150);
  }
  function hostsClick(id: string) {
    clearTimeout(hostsTimer);
    if (hostsOpen === id && hostsPinned) hostsOpen = null;
    else {
      hostsOpen = id;
      hostsPinned = true;
    }
  }
  const hostsBox: Record<string, HTMLElement> = {};
  $effect(() => dismissable(() => (hostsOpen ? hostsBox[hostsOpen] : undefined), () => hostsOpen !== null, () => (hostsOpen = null)));
  const answerGroup = $derived(answer ? groups.find((g) => g.id === answer!.group) : undefined);
</script>

{#snippet outs(g: SplitGroup)}
  {#if g.outbounds.length}
    {@const o = g.outbounds[0]}
    <span class="sp-out" class:node={o.node} title={g.outbounds.map((x) => x.tag + " · " + t.cxCount(x.conns)).join("\n")}>{o.tag}</span>
    {#if g.outbounds.length > 1}<span class="sp-more">{t.spMoreOut(g.outbounds.length - 1)}</span>{/if}
  {:else}
    <span class="sp-none">{t.spNoOut}</span>
  {/if}
{/snippet}

{#if !groups.length && splits.groups === null && !splits.failed}
  <!-- Until the first read: the same frame with placeholder cards, so the page does not grow when they come in. -->
  <section class="sp sp-wait" aria-labelledby="sp-h" aria-busy="true">
    <div class="sp-hd"><div class="sp-ttl"><h3 id="sp-h">{t.spTitle}</h3></div></div>
    <div class="cx-share sp-share" aria-hidden="true"><div class="empty"></div></div>
    <ul class="sp-list" aria-hidden="true">{#each [0, 1, 2, 3, 4] as k (k)}<li class="spg sk" style:animation-delay="{k * 120}ms"></li>{/each}</ul>
  </section>
{:else if groups.length}
  <section class="sp" aria-labelledby="sp-h">
    <div class="sp-hd">
      <div class="sp-ttl"><h3 id="sp-h">{t.spTitle}</h3></div>
      <form class="sp-ask" class:bad={!!bad} onsubmit={ask}>
        <span class="sp-ask-box">
          {@html ico("search", 15)}
          <input placeholder={t.spLookupPh} aria-label={t.spLookupPh} autocomplete="off" spellcheck="false" data-1p-ignore
            bind:value={q} oninput={() => { bad = ""; if (!q) { answer = null; hot = null; } }} />
          <button type="submit" class="chip" disabled={asking || !q.trim()}>{#if asking}<span class="spin" aria-hidden="true"></span>{/if}{t.spLookup}</button>
        </span>
      </form>
    </div>

    {#if bad || answer}
      <p class="sp-ans" class:err={!!bad} role="status">
        {#if bad}{bad}
        {:else if answer && answerGroup && answer.group !== "" && answer.choice}
          <Rich parts={t.spHitVia(answer.host, name(answerGroup), pickLabel(answer.choice))} />
        {:else if answer && answerGroup && answer.group !== ""}
          <Rich parts={answer.outbounds.length ? t.spHit(answer.host, name(answerGroup), answer.outbounds[0].tag) : t.spHitNew(answer.host, name(answerGroup))} />
        {:else if answer}
          <Rich parts={t.spMiss(answer.host)} />
        {/if}
      </p>
    {/if}

    <div class="cx-share sp-share" aria-hidden="true">
      {#each shown as g (g.id)}
        {#if bytes(g) > 0}
          <div class:dim={hot !== null && hot !== g.id} title="{name(g)} · {fmtBytes(bytes(g))} · {pct(bytes(g))}%"
            style="flex-grow:{bytes(g)};background:{color(g)}"
            onpointerenter={() => (hot = g.id)} onpointerleave={() => (hot = answer ? answer.group : null)}></div>
        {/if}
      {/each}
      {#if !sum}<div class="empty"></div>{/if}
    </div>

    <ul class="sp-list" bind:this={list}>
      {#each shown as g, i (g.id)}
        <li class="spg" class:idle={!g.conns && !g.active} class:hot={hot === g.id} class:dim={hot !== null && hot !== g.id} class:lifted={dragging === g.id}
          style:animation-delay="{i * 40}ms" animate:flip={{ duration: reduced ? 0 : 500, easing: settle }}
          onpointerenter={() => { if (!dragging) hot = g.id; }} onpointerleave={() => { if (!dragging) hot = answer ? answer.group : null; }}>
          <button type="button" class="spg-grip" data-grip={g.id} aria-label={t.spDrag(name(g))}
            onpointerdown={(e) => dragStart(e, g.id)} onpointermove={dragMove} onpointerup={() => dragEnd(true)} onpointercancel={() => dragEnd(false)}
            onkeydown={(e) => gripKey(e, g.id)}><svg aria-hidden="true" width="8" height="14" viewBox="0 0 8 14" fill="currentColor"><circle cx="2" cy="2" r="1.3" /><circle cx="6" cy="2" r="1.3" /><circle cx="2" cy="7" r="1.3" /><circle cx="6" cy="7" r="1.3" /><circle cx="2" cy="12" r="1.3" /><circle cx="6" cy="12" r="1.3" /></svg></button>
          <div class="spg-hd">
            <span class="spg-ico" style="--c:{color(g)}">{@html ico(groupIcon(g), 16)}{#if g.active}<span class="spg-live" role="img" data-tip={t.spActive(g.active)} aria-label={t.spActive(g.active)}>{g.active}</span>{/if}</span>
            <b>{name(g)}</b>
            <span class="spg-v"><span>{fmtBytes(bytes(g))}</span>{#if sum}{" · " + pct(bytes(g)) + "%"}{/if}</span>
          </div>
          {#if splits.choosable && g.id !== "" && picks(g).length > 1}
            <div class="spg-route">
              <span class="spg-l">{t.spVia}</span>
              <RoutePick options={picks(g)} value={g.choice ?? ""} label={name(g) + " · " + t.spVia} busy={picking === g.id} onpick={(v) => pick(g, v)} />
            </div>
          {/if}
          <div class="spg-route">
            <span class="spg-l">{t.spOut}</span>
            {@render outs(g)}
          </div>
          {#if g.hosts.length}
            <div class="spg-route">
              <span class="spg-l">{t.spHostsL}</span>
              <div class="sp-hosts" role="group" bind:this={hostsBox[g.id]} onpointerenter={(e) => hostsEnter(e, g.id)} onpointerleave={(e) => hostsLeave(e, g.id)}>
                <button type="button" class="sp-hosts-btn" aria-expanded={hostsOpen === g.id} aria-controls="sp-hosts-{i}" aria-label={name(g) + " · " + t.spHostsL + " " + t.spHosts(g.hosts.length)}
                  onclick={() => hostsClick(g.id)}><span>{t.spHosts(g.hosts.length)}</span><svg aria-hidden="true" width="10" height="10" viewBox="0 0 12 12" fill="none"><path d="M3 4.5 6 7.5l3-3" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round" /></svg></button>
                {#if hostsOpen === g.id}<ul class="sp-hosts-pop" id="sp-hosts-{i}" out:fade={{ duration: reduced ? 0 : 120 }}>{#each g.hosts as h (h)}<li>{h}</li>{/each}</ul>{/if}
              </div>
            </div>
          {/if}
        </li>
      {/each}
      {#if mark}<li class="sp-mark" aria-hidden="true" style="left:{mark.x}px;top:{mark.y}px;width:{mark.w}px;height:{mark.h}px"></li>{/if}
    </ul>
    {#if splits.failed}<p class="sp-ft">{t.spFailed}</p>{/if}
  </section>
{/if}
