<script lang="ts">
  // 我的分流: today's traffic by the server's split groups, a share bar and
  // one card per group with where it went out; a box asks which group a
  // host falls in. Where the server lets them, members pick a route per
  // group.
  import { chooseSplit, followSplits, groupIcon, lookupSplit, SERVER, splits, type SplitGroup, type SplitLookup } from "../lib/splits.svelte";
  import { toast } from "../lib/toast.svelte";
  import RoutePick, { type PickOption } from "./RoutePick.svelte";
  import { fmtBytes } from "../lib/conns.svelte";
  import { findNode, nodes } from "../lib/outbound.svelte";
  import { dismissable, tr, ui } from "../lib/state.svelte";
  import { ico } from "../lib/icons";
  import Rich from "./Rich.svelte";

  const t = $derived(tr());
  $effect(() => {
    if (ui.view === "ob") return followSplits();
  });

  // The groups' colors: the accent from strong to faint in the order the
  // server names them; the rest is gray.
  const MIX = [100, 76, 58, 43, 31, 22];
  const color = (i: number, g: SplitGroup) =>
    g.id === "" ? "var(--tick)" : `color-mix(in oklab,var(--accent) ${MIX[i] ?? 22}%,var(--zone2))`;

  const groups = $derived(splits.groups ?? []);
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

{#if groups.length}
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
      {#each groups as g, i (g.id)}
        {#if bytes(g) > 0}
          <div class:dim={hot !== null && hot !== g.id} title="{name(g)} · {fmtBytes(bytes(g))} · {pct(bytes(g))}%"
            style="flex-grow:{bytes(g)};background:{color(i, g)}"
            onpointerenter={() => (hot = g.id)} onpointerleave={() => (hot = answer ? answer.group : null)}></div>
        {/if}
      {/each}
      {#if !sum}<div class="empty"></div>{/if}
    </div>

    <ul class="sp-list">
      {#each groups as g, i (g.id)}
        <li class="spg" class:idle={!g.conns && !g.active} class:hot={hot === g.id} class:dim={hot !== null && hot !== g.id}
          style:animation-delay="{i * 40}ms" onpointerenter={() => (hot = g.id)} onpointerleave={() => (hot = answer ? answer.group : null)}>
          <div class="spg-hd">
            <span class="spg-ico" style="--c:{color(i, g)}">{@html ico(groupIcon(g), 16)}{#if g.active}<span class="spg-live" role="img" data-tip={t.spActive(g.active)} aria-label={t.spActive(g.active)}>{g.active}</span>{/if}</span>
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
                {#if hostsOpen === g.id}<ul class="sp-hosts-pop" id="sp-hosts-{i}">{#each g.hosts as h (h)}<li>{h}</li>{/each}</ul>{/if}
              </div>
            </div>
          {/if}
        </li>
      {/each}
    </ul>
    {#if splits.failed}<p class="sp-ft">{t.spFailed}</p>{/if}
  </section>
{/if}
