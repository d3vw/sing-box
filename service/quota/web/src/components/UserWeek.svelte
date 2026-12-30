<script lang="ts">
  // Seven-day sparkline for one user. The pointer (or the arrow keys) picks
  // a day and the heading swaps from the week's total to that day.
  import type { WeekDay } from "../lib/types";
  import { clamp, isMouse, tr } from "../lib/state.svelte";

  let { week, sum, name }: { week: WeekDay[]; sum: string; name: string } = $props();
  const t = $derived(tr());
  let active = $state<number | null>(null);
  let kbd = false;
  let timer = 0;
  let plot = $state<HTMLElement>();

  const geom = $derived.by(() => {
    const n = week.length;
    const pts = week.map((d, i) => ({
      x: ((i + 0.5) / n) * 100, // over the middle of its weekday below
      y: 96 - Math.max(0, d.h) * 0.86,
    }));
    const line = pts.map((p, i) => `${i ? "L" : "M"}${p.x.toFixed(2)},${p.y.toFixed(2)}`).join(" ");
    const area = `${line} L${pts[n - 1].x.toFixed(2)},100 L${pts[0].x.toFixed(2)},100 Z`;
    return { pts, line, area };
  });
  const day = $derived(active === null ? null : week[active]);
  const flat = $derived(week.every((d) => d.h === 0));

  function select(i: number | null) {
    clearTimeout(timer);
    active = i;
  }
  function reset() {
    kbd = false;
    select(null);
  }
  function resetLater() {
    clearTimeout(timer);
    timer = setTimeout(reset, 1600);
  }
  function pickAt(x: number) {
    const r = plot!.getBoundingClientRect();
    if (!r.width || !week.length) return;
    kbd = false;
    select(clamp(Math.floor(((x - r.left) / r.width) * week.length), 0, week.length - 1));
  }
  function keydown(e: KeyboardEvent) {
    const n = week.length;
    const cur = active === null ? n - 1 : active;
    const next = ({ ArrowLeft: cur - 1, ArrowRight: cur + 1, Home: 0, End: n - 1 } as Record<string, number>)[e.key];
    if (next == null) return;
    e.preventDefault();
    kbd = true;
    select(clamp(next, 0, n - 1));
  }
</script>

<div
  class="u-spark"
  class:on={day !== null}
  role="group"
  tabindex="0"
  aria-label={t.weekAria(name)}
  onpointermove={(e) => { if (isMouse(e) || e.buttons) pickAt(e.clientX); }}
  onpointerdown={(e) => { if (isMouse(e)) return; (e.currentTarget as HTMLElement).setPointerCapture(e.pointerId); pickAt(e.clientX); }}
  onpointerup={(e) => { if (!isMouse(e)) resetLater(); }}
  onpointercancel={reset}
  onpointerleave={(e) => { if (isMouse(e)) reset(); }}
  onkeydown={keydown}
  onblur={() => { if (kbd) reset(); }}>
  <div class="u-spark-hd">
    <span>{day ? (day.ago === 0 ? t.tipToday : t.dayLabel(day.m, day.d, day.w)) : t.lastDays(week.length)}</span>
    {#key day ? day.ago : "sum"}
      <b class="num">{day ? day.used : sum}</b>
    {/key}
  </div>
  <div class="u-plot" bind:this={plot}>
    <svg viewBox="0 0 100 100" preserveAspectRatio="none" aria-hidden="true">
      <line class="base" x1="0" y1="96" x2="100" y2="96" />
      {#if !flat}<path class="area" d={geom.area} />{/if}
      <path class="line" d={geom.line} />
    </svg>
    {#if day}
      <i class="u-guide" style="left:{geom.pts[active!].x}%"></i>
      <i class="u-dot" style="left:{geom.pts[active!].x}%;top:{geom.pts[active!].y}%"></i>
    {/if}
  </div>
  <div class="u-spark-axis" aria-hidden="true">
    {#each week as d, i (d.ago)}
      <span class:on={i === active} class:today={d.ago === 0}>{d.ago === 0 ? t.todayShort : t.wdShort[d.w]}</span>
    {/each}
  </div>
</div>
