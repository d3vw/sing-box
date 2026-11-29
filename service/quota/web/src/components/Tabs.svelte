<script lang="ts" generics="V extends string">
  // The page tabs: traffic, outbound (with the outbound in use) and
  // connections (with the active count). An accent line under the tab picked
  // slides to the next one, taking its width. Arrow keys move between tabs,
  // Home and End to either end.
  import { onMount } from "svelte";
  import { ico, type IconName } from "../lib/icons";
  import { tr } from "../lib/state.svelte";

  interface TabItem<V> {
    v: V;
    icon: IconName;
    label: string;
    badge?: string | number | null;
  }
  let { items, value, onpick }: { items: TabItem<V>[]; value: V; onpick: (v: V) => void } = $props();
  const t = $derived(tr());
  const index = $derived(Math.max(0, items.findIndex((x) => x.v === value)));

  let list = $state<HTMLElement>();
  let line = $state<{ x: number; w: number } | null>(null);
  // The first measure puts the line in place; it slides only after that.
  let slide = $state(false);
  // On a narrow phone the icons drop once the labels no longer fit, so the three names stay readable.
  let narrow = $state(false);
  let tight = $state<string | null>(null);
  const sig = $derived(items.map((it) => it.label + "|" + String(it.badge ?? "").length).join("/"));
  const icons = $derived(!narrow || tight !== sig);
  onMount(() => {
    const mq = matchMedia("(max-width:767px)");
    const apply = () => {
      narrow = mq.matches;
      if (!narrow) tight = null;
    };
    apply();
    mq.addEventListener("change", apply);
    return () => mq.removeEventListener("change", apply);
  });
  $effect(() => {
    void sig;
    void narrow;
    void tight;
    const el = list?.children[index] as HTMLElement | undefined;
    if (!list || !el) return;
    const measure = () => {
      if (!el.offsetWidth) return;
      if (!line || line.x !== el.offsetLeft || line.w !== el.offsetWidth) line = { x: el.offsetLeft, w: el.offsetWidth };
    };
    measure();
    // Badges change width as their numbers and names change.
    const ro = new ResizeObserver(measure);
    for (const b of list.querySelectorAll("button")) ro.observe(b);
    ro.observe(list);
    if (narrow) el.scrollIntoView?.({ block: "nearest", inline: "nearest" });
    if (narrow && tight !== sig && list.scrollWidth > list.clientWidth + 1) tight = sig;
    return () => ro.disconnect();
  });
  $effect(() => {
    if (!line || slide) return;
    const id = requestAnimationFrame(() => (slide = true));
    return () => cancelAnimationFrame(id);
  });

  function key(e: KeyboardEvent) {
    const last = items.length - 1;
    const to = e.key === "ArrowRight" ? Math.min(last, index + 1) : e.key === "ArrowLeft" ? Math.max(0, index - 1) : e.key === "Home" ? 0 : e.key === "End" ? last : -1;
    if (to < 0) return;
    e.preventDefault();
    onpick(items[to].v);
    (list?.children[to] as HTMLElement | undefined)?.focus();
  }
</script>

<div class="tabs" role="tablist" aria-label={t.tabsLabel} tabindex="-1" bind:this={list} onkeydown={key}>
  {#each items as it, i (it.v)}
    <button type="button" role="tab" id="tab-{it.v}" aria-selected={i === index} aria-controls="view-{it.v}" tabindex={i === index ? 0 : -1}
      onclick={() => { if (i !== index) onpick(it.v); }}>
      {#if icons}{@html ico(it.icon, 17)}{/if}<span>{it.label}</span>
      {#if it.badge != null && it.badge !== ""}
        <span class="tab-b" class:n={typeof it.badge === "number"} title={typeof it.badge === "string" ? it.badge : undefined}>{it.badge}</span>
      {/if}
    </button>
  {/each}
  {#if line}<i class="tab-line" class:slide aria-hidden="true" style:translate="{line.x + 4}px 0" style:width="{line.w - 8}px"></i>{/if}
</div>
