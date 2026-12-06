<script lang="ts">
  // The page's confirm box: Escape, a click outside and Cancel all say no.
  import { asking, type Ask } from "../lib/ask.svelte";
  import { closeDialog, openDialog, tr } from "../lib/state.svelte";

  const t = $derived(tr());
  let dlg = $state<HTMLDialogElement>();
  let downOutside = false;
  // The question on screen, kept while the box fades out.
  let q = $state<Ask | null>(null);

  $effect(() => {
    if (asking.q && dlg) {
      q = asking.q;
      openDialog(dlg);
    }
  });
  function done(yes: boolean) {
    const was = asking.q;
    asking.q = null;
    closeDialog(dlg);
    was?.resolve(yes);
  }
</script>

<dialog class="ask" aria-labelledby="ask-t" bind:this={dlg}
  onkeydown={(e) => { if (e.key === "Escape") { e.preventDefault(); e.stopPropagation(); done(false); } }}
  oncancel={(e) => { e.preventDefault(); done(false); }}
  onclose={() => { if (asking.q) done(false); }}
  onpointerdown={(e) => (downOutside = e.target === dlg)}
  onclick={(e) => { if (downOutside && e.target === dlg) done(false); downOutside = false; }}>
  {#if q}
    <div class="ask-box">
      <h3 id="ask-t">{q.title}</h3>
      <div class="ask-btns">
        <!-- svelte-ignore a11y_autofocus -->
        <button type="button" class="btn-sec" autofocus onclick={() => done(false)}>{t.askCancel}</button>
        <button type="button" class="btn-pri" class:danger={q.danger} onclick={() => done(true)}>{q.ok}</button>
      </div>
    </div>
  {/if}
</dialog>
