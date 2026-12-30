<script lang="ts">
  // The network quality test at the top of the connections tab. Folded it
  // is one line: the title, the verdict, the three numbers and the button;
  // "Curve" (or a click anywhere on the line) unfolds the per-packet curve
  // below. While testing, the top edge doubles as a progress bar.
  import { slide } from "svelte/transition";
  import type { NetQuality } from "../lib/nq.svelte";
  import { shiny } from "../lib/shiny";
  import { reduced, tr } from "../lib/state.svelte";
  import { ico } from "../lib/icons";
  import NqPlot from "./NqPlot.svelte";
  import Reading from "./Reading.svelte";

  let { nq }: { nq: NetQuality } = $props();
  const t = $derived(tr());
  const f = $derived(nq.frame(t));
  const hasStats = $derived(f.running || f.stats.some((s) => s.v !== null));
  let open = $state(false);
  const shown = $derived(open && f.hasPlot);

  function start() {
    nq.start();
    open = true;
  }
  function toggleFrom(e: MouseEvent) {
    if (f.hasPlot && !(e.target as Element).closest("button")) open = !open;
  }
  $effect(() => {
    if (!shown) nq.hide();
  });
</script>

<section class="nqp" class:open={shown}>
  {#if f.running}<i class="nqp-prog" aria-hidden="true" style:width="{f.progress * 100}%"></i>{/if}
  <!-- svelte-ignore a11y_click_events_have_key_events, a11y_no_static_element_interactions -->
  <div class="nqp-hd" class:can={f.hasPlot} onclick={toggleFrom}>
    <h2>{@html ico("pulse", 17, 1.5)}{t.nqTitle}</h2>
    {#key f.tone}
      <span class="nq-st {f.phase === 'idle' ? 't-hint' : 't-' + f.tone}" role="status">
        {#if f.phase !== "idle" && !f.running}<i class="nq-dot {f.tone}"></i>{/if}
        {#if f.running}<span class="shiny" use:shiny>{t.testing}</span>{:else}<span>{f.phase === "idle" ? t.nqHint : f.status}</span>{/if}
      </span>
    {/key}
    {#if hasStats}
      <span class="nqp-stats">
        {#each f.stats as s, i (i)}<span><span class="l">{s.l}</span><Reading value={s.v} unit={s.u} digits={s.dg} /></span>{/each}
      </span>
    {/if}
    <span class="nqp-act">
      <button type="button" class="btn-sec nqp-btn" disabled={f.running} onclick={start}>
        {#if f.running}<span class="nq-fill" style:width="{f.progress * 100}%"></span>{:else}{@html ico(f.phase === "idle" ? "play" : "again", 14, 1.6)}{/if}
        <span>{f.running ? t.nqRunning(f.elapsed) : f.phase === "idle" ? t.nqStart : t.nqAgain}</span>
      </button>
      {#if f.hasPlot}
        <button type="button" class="nqp-curve" aria-expanded={shown} aria-controls="nqp-body" onclick={() => (open = !open)}>
          {t.nqCurve}{@html ico("chevron", 14, 1.6)}
        </button>
      {/if}
    </span>
  </div>
  {#if shown}
    <div class="nqp-in" id="nqp-body" transition:slide={{ duration: reduced ? 0 : 250 }}>
      <NqPlot {nq} mobile={false} id="cx" />
      <div class="nqp-foot">
        <p role="status">
          {#if f.tip}<span>{f.tip.title}</span><span class:warn={f.tipBad}><b>{f.tip.value}</b>{f.tip.note || ""}</span>
          {:else}<span class="wrap">{t.nqNote}</span>{/if}
        </p>
        <span class="nqp-legend">
          {#if f.stalls.length}<span><i aria-hidden="true"></i>{t.nqStalls(f.stalls.length)}</span>{/if}
          {#if f.stats[0].n}<span>{t.nqLatency} · {f.stats[0].n}</span>{/if}
        </span>
      </div>
    </div>
  {/if}
</section>
