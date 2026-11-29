<script lang="ts">
  import type { Snippet } from "svelte";
  import type { PageUser } from "../lib/types";
  import { dismissable, setLang, setTheme, tr, ui, type Theme } from "../lib/state.svelte";
  import type { Lang } from "../lib/i18n";
  import { ico } from "../lib/icons";
  import Seg from "./Seg.svelte";

  // One row: the node, its inbound and status on the left, the tabs in the
  // middle, theme and language on the right. When the row runs out of room
  // the tabs drop to a second row; on a phone they get a row of their own
  // that sticks to the top.
  let { self, tabs }: { self: PageUser | null; tabs?: Snippet } = $props();
  const t = $derived(tr());
  const dark = $derived(ui.theme === "dark");

  // On phones the theme and language sit behind the "⋯" menu.
  let open = $state(false);
  let box = $state<HTMLElement>();
  $effect(() => dismissable(() => box, () => open, () => (open = false)));
</script>

<header class="hd" class:has-tabs={!!tabs}>
  <div class="hd-top">
    <div class="hd-l">
      <h1 class="hd-title" class:node={!!self}>{self ? self.name : t.title}</h1>
      {#if self}
        <div class="hd-meta">
          <span class="tag">{self.tag}</span>
          <span class="status {self.expired || self.blocked ? 'bad' : 'ok'}"><i></i><span>{self.expired ? t.expired : self.blocked ? t.blocked : t.healthy}</span></span>
        </div>
      {/if}
    </div>
    <div class="hd-r" bind:this={box}>
      <!-- A round button: the sun in light, the moon in dark; the new theme grows from it as a circle. -->
      <button type="button" class="theme-btn" class:dark aria-label={dark ? t.toLight : t.toDark} title={dark ? t.toLight : t.toDark}
        onclick={(e) => setTheme(dark ? "light" : "dark", e.currentTarget)}>
        {@html ico("sun", 19, 1.5, "i-sun")}{@html ico("moon", 18, 1.5, "i-moon")}
      </button>
      <div class="ctl" class:open id="ctl" role="group">
        <div class="ctl-row ctl-theme">
          <span class="ctl-l">{t.themeLabel}</span>
          <Seg label={t.themeLabel} value={ui.theme} options={[{ v: "light", label: t.light }, { v: "dark", label: t.dark }]}
            onpick={(v: Theme, b) => { if (v !== ui.theme) setTheme(v, b); }} />
        </div>
        <div class="ctl-row">
          <span class="ctl-l">{t.langLabel}</span>
          <Seg label={t.langLabel} value={ui.lang} options={[{ v: "zh", label: "中文" }, { v: "en", label: "EN" }]}
            onpick={(v: Lang) => { if (v !== ui.lang) setLang(v); }} />
        </div>
      </div>
      <button type="button" class="menu-btn" id="menu-btn" aria-expanded={open} aria-controls="ctl" aria-label={t.menu} title={t.menu} onclick={() => (open = !open)}>
        {@html ico("more", 18, 1.8)}
      </button>
    </div>
  </div>
  {#if tabs}<div class="hd-tabs">{@render tabs()}</div>{/if}
</header>
