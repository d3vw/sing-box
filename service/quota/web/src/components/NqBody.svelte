<script lang="ts">
  // The numbers, curve and button of the network quality test, as the
  // phone card (mobile) or inside the computer's pop-up.
  import type { NetQuality } from "../lib/nq.svelte";
  import { tr } from "../lib/state.svelte";
  import Reading from "./Reading.svelte";
  import NqPlot from "./NqPlot.svelte";

  let { nq, mobile }: { nq: NetQuality; mobile: boolean } = $props();
  const t = $derived(tr());
  const f = $derived(nq.frame(t));
  const play = $derived(mobile ? nq.seen : true);

</script>

<div class="nq-stats">
  {#each f.stats as s, i (i)}
    <div class="nq-stat">
      <span>{s.l}</span>
      <span class="nq-line"><Reading value={s.v} unit={s.u} digits={s.dg} {play} /><small hidden={!s.n}>{s.n}</small></span>
    </div>
  {/each}
</div>
<NqPlot {nq} {mobile} {play} id={mobile ? "m" : "d"} />
<div class="nq-foot">
  {#if mobile}
    <span class="nq-st t-{f.tone}" role="status">{#if !f.running}<i class="nq-dot {f.tone}"></i><span>{f.status}</span>{/if}</span>
  {:else}
    <!-- The pop-up is too small for a readout on the curve; it reads out here instead. -->
    <p role="status">
      {#if f.tip}<span>{f.tip.title}</span><span class={f.tipBad ? "warn" : null}><b>{f.tip.value}</b>{f.tip.note || ""}</span>
      {:else}<span style="white-space:normal">{t.nqNote}</span>{/if}
    </p>
  {/if}
  <button type="button" class="btn-sec nq-btn" disabled={f.running} onclick={() => nq.start()}><span class="nq-fill" hidden={!f.running} style:width="{f.progress * 100}%"></span><span>{f.running ? t.nqRunning(f.elapsed) : f.phase === "idle" ? t.nqStart : t.nqAgain}</span></button>
</div>
