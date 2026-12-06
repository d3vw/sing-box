<script lang="ts">
  // The page's confirm box: Escape, a click outside and Cancel all say no.
  import { asking } from "../lib/ask.svelte";
  import { tr } from "../lib/state.svelte";

  const t = $derived(tr());
  let dlg = $state<HTMLDialogElement>();
  let downOutside = false;

  $effect(() => {
    if (asking.q && dlg && !dlg.open) dlg.showModal();
  });
  function done(yes: boolean) {
    const q = asking.q;
    asking.q = null;
    dlg?.close();
    q?.resolve(yes);
  }
</script>

<dialog class="ask" aria-labelledby="ask-t" bind:this={dlg}
  oncancel={(e) => { e.preventDefault(); done(false); }}
  onpointerdown={(e) => (downOutside = e.target === dlg)}
  onclick={(e) => { if (downOutside && e.target === dlg) done(false); downOutside = false; }}>
  {#if asking.q}
    <div class="ask-box">
      <h3 id="ask-t">{asking.q.title}</h3>
      <div class="ask-btns">
        <!-- svelte-ignore a11y_autofocus -->
        <button type="button" class="btn-sec" autofocus onclick={() => done(false)}>{t.askCancel}</button>
        <button type="button" class="btn-pri" class:danger={asking.q.danger} onclick={() => done(true)}>{asking.q.ok}</button>
      </div>
    </div>
  {/if}
</dialog>
