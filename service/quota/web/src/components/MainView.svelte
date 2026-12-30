<script lang="ts">
  import { onDestroy } from "svelte";
  import type { PageData, PageUser } from "../lib/types";
  import type { ChartLink } from "../lib/link";
  import { NetQuality } from "../lib/nq.svelte";
  import { isMouse, tr } from "../lib/state.svelte";
  import Remain from "./Remain.svelte";
  import Daily from "./Daily.svelte";
  import Heatmap from "./Heatmap.svelte";
  import HeatmapMobile from "./HeatmapMobile.svelte";
  import NqBody from "./NqBody.svelte";
  import { ico } from "../lib/icons";
  import Updated from "./Updated.svelte";
  import Tip from "./Tip.svelte";

  let { data, self }: { data: PageData; self: PageUser } = $props();
  const t = $derived(tr());
  // Where usage likely stands at the end, dashed on from the pointer.
  const ahead = $derived(data.forecast && data.forecast.pos > self.p ? data.forecast : null);
  // Pointing at the ruler explains the even-pace line and the dashes.
  const pace = $derived(data.pace);
  let onRuler = $state(false);
  const tipStyle = $derived(pace === null ? "" : pace > 60 ? `right:${100 - pace}%` : pace < 40 ? `left:${pace}%` : `left:${pace}%;translate:-50% 0`);
  const link: ChartLink = $state({ bars: null, heat: null });
  // The network quality test lives on the connections tab; without that
  // tab it closes this page instead.
  // svelte-ignore state_referenced_locally
  const nq = data.conns ? null : new NetQuality(self.tag + "/" + self.name);
  onDestroy(() => nq?.destroy());

  // On a phone the network quality card sits low on the page: its numbers
  // and curve move once it scrolls into view.
  let card = $state<HTMLElement>();
  $effect(() => {
    if (!card || !nq || nq.seen) return;
    const ob = new IntersectionObserver((es) => {
      if (es.some((x) => x.isIntersecting)) {
        nq!.seen = true;
        ob.disconnect();
      }
    }, { threshold: 0.25 });
    ob.observe(card);
    return () => ob.disconnect();
  });
</script>

<div class="card no-side">
  <section class="main">
    <Remain {data} {self} />
    <div class="ruler {self.tone}" style="--p:{self.p}%;--pu:{self.pu}%;--pace:{pace ?? 0}%;--pf:{ahead?.pos ?? self.p}%">
      <div class="rl-track" role="presentation" onpointerenter={(e) => (onRuler = isMouse(e))} onpointerleave={() => (onRuler = false)}>
        <i class="rl-minor"></i><i class="rl-major"></i><i class="rl-end"></i><i class="rl-base"></i><i class="rl-up"></i><i class="rl-down"></i>{#if ahead}<i class="rl-fc"></i>{/if}<i class="rl-ptr"></i>{#if pace !== null}<i class="rl-pace"></i>{/if}
        <span class="rl-label" class:flip={self.p > 70} class:flip-m={self.p > 55}>{t.used(self.used, self.usedPct)}</span>
        {#if pace !== null}
          <Tip tip={onRuler ? { title: t.paceTip(self.usedPct, pace), value: t.pace + " " + Math.round(pace) + "% · " + t.paceDiff(self.p - pace), note: ahead ? t.rulerTip(ahead.pos, ahead.end) : null } : null} style={tipStyle} />
        {/if}
      </div>
      <div class="rl-ticks">{#each self.ticks as tick, i (i)}<span>{tick}</span>{/each}</div>
      <div class="ud">
        <span><i style="background:var(--up)"></i><span>{t.upload}</span><b class="strong">{self.up}</b></span>
        <span><i style="background:var(--down)"></i><span>{t.download}</span><b class="strong">{self.down}</b></span>
        {#if pace !== null}<span><i class="ud-pace"></i><span>{t.pace}</span><b class="strong">{Math.round(pace)}%</b><span>{t.paceDiff(self.p - pace)}</span></span>{/if}
        {#if ahead}<span><i class="ud-fc"></i><span>{t.rulerEnd(ahead.end)}</span><b class="strong">{t.rulerUsed(ahead.pos)}</b></span>{/if}
      </div>
    </div>
    {#if data.daily || data.heat}
      <div class="charts-wrap"><div class="charts">
        {#if data.daily}<Daily daily={data.daily} vs={data.vs} {link} />{/if}
        {#if data.heat}<Heatmap heat={data.heat} {link} /><HeatmapMobile heat={data.heat} />{/if}
      </div></div>
    {/if}
    {#if nq}
      <section class="chart nq-card" id="nq-card" bind:this={card}>
        <div class="nq-hd"><h2>{@html ico("pulse", 17, 1.5)}{t.nqTitle}</h2><span class="nq-note">{t.nqNote}</span></div>
        <div class="nq-body"><NqBody {nq} mobile={true} /></div>
      </section>
    {/if}
    <Updated mobile />
  </section>
</div>
