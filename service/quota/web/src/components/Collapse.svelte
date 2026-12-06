<script lang="ts">
  // Expand / collapse. `drop` is the network-quality curve: a drop squeezes out
  // of the card's bottom edge on a sticky neck and spreads into the plot (and
  // the reverse on close; scripts/gen-bud.py has the shapes).
  // The card sets --bud-fill / --bud-rim and turns transparent while
  // [data-budding] is present; the filter layer paints the card for that beat.
  import { onDestroy, type Snippet } from "svelte";

  let { open, id, drop = false, children }: { open: boolean; id?: string; drop?: boolean; children: Snippet } = $props();

  const DURATION = 420;
  const DROP_MS = 620;
  const DROP_BACK_MS = 440;

  // svelte-ignore state_referenced_locally
  let mounted = $state(open);
  // svelte-ignore state_referenced_locally
  let wide = $state(open);
  // svelte-ignore state_referenced_locally
  let settled = $state(open);
  let lively = $state(false);
  let skip = $state(0);
  let outer = $state<HTMLDivElement>();
  const gooId = "bud-" + Math.random().toString(36).slice(2, 9);

  const budding = $derived(drop && lively && mounted && !settled);
  const delay = $derived(budding && skip ? `-${skip}ms` : undefined);

  // q is how far open we are (0 shut, 1 open). Reversing mid-way continues
  // from here via a negative animation-delay, instead of jumping.
  // svelte-ignore state_referenced_locally
  const clock = { q: open ? 1 : 0, at: 0, dir: 0 };

  const timers: number[] = [];
  const frames: number[] = [];
  function clearPending() {
    while (timers.length) clearTimeout(timers.pop());
    while (frames.length) cancelAnimationFrame(frames.pop()!);
  }
  onDestroy(clearPending);

  $effect(() => {
    const isOpen = open;
    if (!drop) return;
    const now = performance.now();
    const q =
      clock.dir > 0 ? Math.min(1, clock.q + (now - clock.at) / DROP_MS)
      : clock.dir < 0 ? Math.max(0, clock.q - (now - clock.at) / DROP_BACK_MS)
      : clock.q;
    if (clock.dir === 0 && q === (isOpen ? 1 : 0)) return;
    clock.q = q;
    clock.at = now;
    clock.dir = isOpen ? 1 : -1;
    skip = Math.round(isOpen ? q * DROP_MS : (1 - q) * DROP_BACK_MS);
  });

  $effect(() => {
    const isOpen = open;
    const reduced = matchMedia("(prefers-reduced-motion: reduce)").matches;
    lively = drop && !reduced;
    clearPending();
    if (reduced) {
      mounted = isOpen;
      wide = isOpen;
      settled = isOpen;
      return;
    }
    if (isOpen) {
      mounted = true;
      frames.push(requestAnimationFrame(() => {
        frames.push(requestAnimationFrame(() => (wide = true)));
      }));
      timers.push(window.setTimeout(() => (settled = true), (drop ? DROP_MS * (1 - clock.q) : DURATION) + 60));
      return;
    }
    settled = false;
    wide = false;
    timers.push(window.setTimeout(() => (mounted = false), drop ? DROP_BACK_MS * clock.q : DURATION));
  });

  $effect(() => {
    if (!budding || !outer) return;
    const card = outer.offsetParent as HTMLElement | null;
    outer.style.setProperty("--bud-top", `${outer.offsetTop + (card?.clientTop ?? 0)}px`);
  });
</script>

{#if mounted}
  {#if drop}
    <div
      bind:this={outer}
      {id}
      data-budding={budding ? "" : undefined}
      style:animation-delay={delay}
      class="collapse-drop"
      class:open
      class:anim-open={open && !settled}
      class:anim-close={!open}
    >
      {#if budding}
        <div aria-hidden="true" class="bud-membrane" style:filter="url(#{gooId})">
          <span class="bud-card"></span>
          <span class="bud-blob" class:out={open} class:in={!open} style:animation-delay={delay}></span>
          <span class="bud-neck" class:out={open} class:in={!open} style:animation-delay={delay}></span>
        </div>
        <svg aria-hidden="true" width="0" height="0" class="collapse-goo">
          <filter id={gooId} color-interpolation-filters="sRGB">
            <feGaussianBlur in="SourceGraphic" stdDeviation="8" result="blur" />
            <feColorMatrix in="blur" mode="matrix" values="1 0 0 0 0  0 1 0 0 0  0 0 1 0 0  0 0 0 22 -10" result="goo" />
            <feMorphology in="goo" operator="dilate" radius="1" result="fat" />
            <feFlood style:flood-color="var(--bud-rim)" result="ink" />
            <feComposite in="ink" in2="fat" operator="in" result="rim" />
            <feMerge>
              <feMergeNode in="rim" />
              <feMergeNode in="goo" />
            </feMerge>
          </filter>
        </svg>
      {/if}
      <div class="collapse-cell" class:anim-open={open && !settled} class:anim-close={!open}>
        {@render children()}
      </div>
    </div>
  {:else}
    <div {id} class="collapse-drop" class:open={wide}>
      <div class="collapse-cell">
        {@render children()}
      </div>
    </div>
  {/if}
{/if}
