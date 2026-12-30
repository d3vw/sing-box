<script lang="ts">
  import { flip } from "svelte/animate";
  import { cubicOut } from "svelte/easing";
  import { dismiss, hold, toasts } from "../lib/toast.svelte";
  import { reduced, tr } from "../lib/state.svelte";
  import { XIcon } from "../lib/icons";
  const t = $derived(tr());
  // Shrinks with scale, not transform: flip places the leaving toast with that.
  const leave = (_: Element) => ({ duration: reduced ? 0 : 160, easing: cubicOut, css: (p: number) => `opacity:${p};scale:${0.96 + 0.04 * p}` });
</script>

<div class="toasts" id="toasts" aria-live="polite" role="presentation" onpointerenter={() => hold(true)} onpointerleave={() => hold(false)}>
  {#each toasts as o (o.id)}
    <div class="toast" class:err={o.tone === "err"} role="status" out:leave animate:flip={{ duration: reduced ? 0 : 220, easing: cubicOut }}>
      <i></i>
      <div class="toast-b"><b>{o.title}</b>{#if o.body}<span>{o.body}</span>{/if}</div>
      {#if o.action}
        {@const action = o.action}
        <button type="button" class="link" onclick={() => { dismiss(o.id); action.run(); }}>{action.label}</button>
      {/if}
      <button type="button" class="toast-x" aria-label={t.dismiss} title={t.dismiss} onclick={() => dismiss(o.id)}>{@html XIcon}</button>
    </div>
  {/each}
</div>
