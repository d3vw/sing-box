<script lang="ts">
  // A split group's outbound picker: a small button that opens a list,
  // worked like a native select with the arrow keys, Enter and Escape.
  import { clamp, dismissable } from "../lib/state.svelte";

  export interface PickOption {
    value: string;
    label: string;
    /** A second line under the label. */
    sub?: string;
  }
  let { options, value, label, busy = false, onpick }: { options: PickOption[]; value: string; label: string; busy?: boolean; onpick: (v: string) => void } = $props();
  const uid = $props.id();
  let open = $state(false);
  let act = $state(0);
  let up = $state(false);
  let box = $state<HTMLElement>();
  let btn = $state<HTMLButtonElement>();
  let list = $state<HTMLElement>();
  const cur = $derived(options.find((o) => o.value === value) ?? options[0]);

  function close(focus = false) {
    open = false;
    if (focus) btn?.focus();
  }
  function openList() {
    if (busy) return;
    const r = btn!.getBoundingClientRect(), below = innerHeight - r.bottom;
    up = below < options.length * 46 + 22 && r.top > below;
    open = true;
    act = Math.max(0, options.findIndex((o) => o.value === value));
    queueMicrotask(() => list?.focus({ preventScroll: true }));
  }
  function choose(i: number) {
    close(true);
    if (options[i].value !== value) onpick(options[i].value);
  }
  function listKey(e: KeyboardEvent) {
    if (e.key === "Tab") { close(); return; }
    const run = ({
      ArrowDown: () => (act = clamp(act + 1, 0, options.length - 1)),
      ArrowUp: () => (act = clamp(act - 1, 0, options.length - 1)),
      Home: () => (act = 0),
      End: () => (act = options.length - 1),
      Enter: () => choose(act),
      " ": () => choose(act),
      Escape: () => close(true),
    } as Record<string, () => void>)[e.key];
    if (!run) return;
    e.preventDefault();
    e.stopPropagation();
    run();
  }
  $effect(() => dismissable(() => box, () => open, () => close()));
</script>

<div class="rp" class:up bind:this={box}>
  <button type="button" class="rp-btn" class:set={value !== ""} aria-haspopup="listbox" aria-expanded={open} aria-controls="{uid}-l" aria-label={label + ": " + cur?.label}
    aria-busy={busy} bind:this={btn} onclick={() => (open ? close() : openList())}
    onkeydown={(e) => { if (["ArrowDown", "ArrowUp"].includes(e.key)) { e.preventDefault(); openList(); } }}>
    {#if busy}<span class="spin" aria-hidden="true"></span>{/if}
    <span>{cur?.label}</span><svg aria-hidden="true" width="10" height="10" viewBox="0 0 12 12" fill="none"><path d="M3 4.5 6 7.5l3-3" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round" /></svg>
  </button>
  <ul class="sel-list rp-list" id="{uid}-l" role="listbox" tabindex="-1" aria-label={label} hidden={!open} aria-activedescendant="{uid}-o{act}" bind:this={list} onkeydown={listKey}>
    {#each options as o, i (o.value)}
      <li role="option" id="{uid}-o{i}" aria-selected={o.value === value} class:act={i === act} onpointerenter={() => (act = i)} onclick={() => choose(i)} onkeydown={() => {}}>
        <svg aria-hidden="true" width="14" height="14" viewBox="0 0 14 14" fill="none"><path d="m3 7.5 2.5 2.5L11 4.5" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round" /></svg>
        <span class="rp-o"><span>{o.label}</span>{#if o.sub}<small>{o.sub}</small>{/if}</span>
      </li>
    {/each}
  </ul>
</div>
