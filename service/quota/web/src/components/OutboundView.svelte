<script lang="ts">
  import { tick } from "svelte";
  import type { Profile } from "../lib/types";
  import { findNode, latency, nodeAPI, nodes, parseSS, setNodes } from "../lib/outbound.svelte";
  import { shiny } from "../lib/shiny";
  import { clamp, reduced, tr } from "../lib/state.svelte";
  import { toast } from "../lib/toast.svelte";
  import { ico, XIcon } from "../lib/icons";
  import { loadSplits } from "../lib/splits.svelte";
  import CipherSelect from "./CipherSelect.svelte";
  import SplitsPanel from "./SplitsPanel.svelte";

  let { methods, splits }: { methods: string[]; splits: boolean } = $props();
  const t = $derived(tr());
  const MAX_NODES = 20;

  const ICON = { test: ico("speed", 15), edit: ico("edit", 15), del: ico("trash", 15) };

  // The latency test: good, fair or poor.
  const tone = (ms: number) => (ms < 150 ? "good" : ms < 400 ? "fair" : "poor");
  async function testOne(p: Profile) {
    latency[p.id] = { busy: true };
    try {
      const r = await nodeAPI("test", { id: p.id });
      latency[p.id] = r.ok && r.j.delay != null ? { ms: r.j.delay } : { err: r.j.error || t.requestFailed };
    } catch {
      latency[p.id] = { err: t.requestFailed };
    }
  }
  // One node after another, so the list doesn't light up all at once.
  async function testAll() {
    for (const p of nodes.profiles) if (!latency[p.id]?.busy) await testOne(p);
  }

  let switching = $state<string | null>(null);
  async function activate(id: string) {
    if (id === nodes.active || switching !== null) return;
    switching = id;
    try {
      const r = await nodeAPI("activate", { id });
      if (!r.ok) {
        toast({ tone: "err", title: t.obSwitchFail, body: r.j.error || t.requestFailed });
        return;
      }
      setNodes(r.j);
      if (splits) loadSplits();
      const p = findNode(id);
      toast({ tone: "ok", title: p ? t.obSwitched(p.name) : t.obSwitchedDefault, body: t.obReconnect });
    } catch {
      toast({ tone: "err", title: t.obSwitchFail, body: t.requestFailed });
    } finally {
      switching = null;
    }
  }
  async function remove(p: Profile) {
    if (!confirm(t.obDeleteConfirm(p.name))) return;
    try {
      const r = await nodeAPI("delete", { id: p.id });
      if (!r.ok) {
        toast({ tone: "err", title: t.requestFailed, body: r.j.error });
        return;
      }
      const was = nodes.active === p.id;
      setNodes(r.j);
      delete latency[p.id];
      if (editing === p.id) close(true);
      toast({ tone: "ok", title: t.obDeleted, body: was ? t.obBackToDefault : "" });
    } catch {
      toast({ tone: "err", title: t.requestFailed });
    }
  }

  let list = $state<HTMLElement>();
  function itemKey(e: KeyboardEvent, id: string) {
    if (e.key === " " || e.key === "Enter") {
      e.preventDefault();
      activate(id);
      return;
    }
    const items = Array.from(list!.querySelectorAll<HTMLElement>(".obp"));
    const i = items.indexOf(e.currentTarget as HTMLElement);
    const next = ({ ArrowDown: i + 1, ArrowRight: i + 1, ArrowUp: i - 1, ArrowLeft: i - 1 } as Record<string, number>)[e.key];
    if (next == null || e.target !== e.currentTarget) return;
    e.preventDefault();
    items[clamp(next, 0, items.length - 1)].focus();
  }

  // The editor adds or changes a node; pasting an ss:// link fills it in.
  interface Values {
    name: string;
    server: string;
    server_port: string;
    method: string;
    password: string;
    mux: boolean;
    padding: boolean;
  }
  type Why = "host" | "port" | "password";
  const blank = (): Values => ({ name: "", server: "", server_port: "", method: "2022-blake3-aes-128-gcm", password: "", mux: false, padding: false });
  let editing = $state<string | null>(null);
  let v = $state<Values>(blank());
  let saved = $state<Values>(blank());
  let st = $state<{ test: "idle" | "testing" | "ok" | "fail"; ms: number; why: string; whyKey: Why | "" }>({ test: "idle", ms: 0, why: "", whyKey: "" });
  let showPw = $state(false);
  let testing = $state(false);
  let saving = $state(false);
  let importText = $state("");
  let selOpen = $state(false);
  let select = $state<CipherSelect>();
  let form = $state<HTMLFormElement>();
  let nameInput = $state<HTMLInputElement>();
  let importInput = $state<HTMLInputElement>();

  const same = (a: Values, b: Values) => (Object.keys(a) as (keyof Values)[]).every((k) => a[k] === b[k]);
  const dirty = $derived(editing !== null && !same(v, saved));

  function invalid(x: Values): Why | "" {
    if (!x.server.trim()) return "host";
    const port = Number(x.server_port.trim());
    if (!/^\d+$/.test(x.server_port.trim()) || port < 1 || port > 65535) return "port";
    if (!x.password) return "password";
    return "";
  }
  function fail(why: string, key: Why | "" = "") {
    st.test = "fail";
    st.why = why;
    st.whyKey = key;
  }

  async function open(id: string) {
    if (editing !== null && dirty && editing !== id && !confirm(t.obDiscard)) return;
    const p = id ? findNode(id) : null;
    editing = p ? id : "";
    saved = p
      ? { name: p.name, server: p.server, server_port: String(p.server_port), method: p.method, password: p.password, mux: !!p.mux, padding: !!p.padding }
      : blank();
    v = { ...saved };
    st = { test: "idle", ms: 0, why: "", whyKey: "" };
    showPw = false;
    importText = "";
    await tick();
    if (matchMedia("(max-width:1000px)").matches) form?.scrollIntoView({ behavior: reduced ? "auto" : "smooth", block: "start" });
    (p ? nameInput : importInput)?.focus({ preventScroll: true });
  }
  function close(force: boolean) {
    if (!force && dirty && !confirm(t.obDiscard)) return;
    editing = null;
    select?.close();
  }

  function runImport() {
    const x = parseSS(importText);
    if (!x) {
      toast({ tone: "err", title: t.obImportBad });
      return;
    }
    v = { name: x.name || v.name, server: x.server, server_port: x.server_port, method: x.method, password: x.password, mux: v.mux, padding: v.padding };
    importText = "";
    st.test = "idle";
    toast({ tone: "ok", title: t.obImported });
  }

  // The guide without nodes: a pasted link opens the editor filled in, to
  // look over before saving.
  let guideLink = $state("");
  let guideBad = $state(false);
  let guideInput = $state<HTMLInputElement>();
  async function guideImport() {
    if (!guideLink.trim()) {
      guideInput?.focus();
      return;
    }
    const x = parseSS(guideLink);
    if (!x) {
      guideBad = true;
      return;
    }
    await open("");
    v = { ...v, name: x.name, server: x.server, server_port: x.server_port, method: x.method, password: x.password };
    guideLink = "";
    toast({ tone: "ok", title: t.obImported });
  }

  const active = $derived(findNode(nodes.active));
  const activeLat = $derived(active ? latency[active.id] : undefined);

  async function runTest() {
    if (testing) return;
    const bad = invalid(v);
    if (bad) {
      fail(t.why[bad], bad);
      return;
    }
    testing = true;
    st.test = "testing";
    try {
      const r = await nodeAPI("test", { ...v });
      if (r.ok && r.j.delay != null) {
        st.test = "ok";
        st.ms = r.j.delay;
      } else fail(r.j.error || t.requestFailed);
    } catch {
      fail(t.requestFailed);
    } finally {
      testing = false;
    }
  }

  async function submit(e: SubmitEvent) {
    e.preventDefault();
    if (saving) return;
    const bad = invalid(v);
    if (bad) {
      fail(t.why[bad], bad);
      return;
    }
    const body: Record<string, string | boolean> = { ...v };
    if (editing) body.id = editing;
    const wasActive = !!editing && editing === nodes.active;
    saving = true;
    try {
      const r = await nodeAPI("save", body);
      if (!r.ok) {
        toast({ tone: "err", title: t.toastSaveFail, body: r.j.error || t.requestFailed });
        return;
      }
      setNodes(r.j);
      if (st.test === "ok" && r.j.id) latency[r.j.id] = { ms: st.ms };
      close(true);
      toast({ tone: "ok", title: t.obSaved, body: wasActive ? t.obReconnect : t.obPickHint });
    } catch {
      toast({ tone: "err", title: t.toastSaveFail, body: t.requestFailed });
    } finally {
      saving = false;
    }
  }

  const status = $derived(st.test === "ok" ? t.lampOk(st.ms) : st.test === "fail" ? t.lampFail : dirty ? t.obUnsaved : t.lampIdle);
  const invalidField = (k: Why) => st.test === "fail" && st.whyKey === k;
</script>

{#snippet item(p: Profile | null)}
  {@const id = p ? p.id : ""}
  {@const on = nodes.active === id}
  {@const l = p ? latency[p.id] : undefined}
  <div class="obp" class:on class:busy={switching === id} role="radio" aria-checked={on} tabindex={on ? 0 : -1} data-id={id}
    onclick={() => activate(id)} onkeydown={(e) => itemKey(e, id)}>
    <i class="obp-dot"></i>
    <div class="obp-main">
      <div class="obp-t"><b>{p ? p.name : t.obDefault}</b>{#if on}<span class="obp-use">{t.obInUse}</span>{/if}{#if switching === id}<span class="spin"></span>{/if}</div>
      <div class="obp-s">
        {#if p}
          <span class="num">{p.server}:{p.server_port}</span><span>{p.method}</span>
          {#if p.mux}<span class="tag">{t.mux}</span>{/if}{#if p.padding}<span class="tag">{t.padding}</span>{/if}
        {:else}<span>{t.obDefaultSub}</span>{/if}
      </div>
    </div>
    {#if p}
      {#if l?.busy}<span class="obp-lat"><span class="spin"></span></span>
      {:else if l?.err}<span class="obp-lat poor" title={l.err}>{t.obFail}</span>
      {:else if l && l.ms != null}<span class="obp-lat {tone(l.ms)}">{l.ms} ms</span>
      {:else}<span class="obp-lat"></span>{/if}
      <div class="obp-act">
        {#each [["test", t.obTest, () => testOne(p)], ["edit", t.obEdit, () => open(id)], ["del", t.obDelete, () => remove(p)]] as const as [kind, label, run] (kind)}
          <button type="button" class="obp-b" class:del={kind === "del"} title={label} aria-label={label + " " + p.name}
            onclick={(e) => { e.stopPropagation(); run(); }}>{@html ICON[kind]}</button>
        {/each}
      </div>
    {/if}
  </div>
{/snippet}

<section class="cxv obv" id="ob">
  <div class="cxv-hd">
    <div class="cxv-ttl"><h2>{t.obTitle}</h2><p>{t.obNote}</p></div>
    {#if nodes.profiles.length}
      <div class="obv-tools">
        <button type="button" class="btn-sec ob-sm" id="ob-testall" onclick={testAll}>{@html ico("speed", 15)}{t.obTestAll}</button>
        <button type="button" class="btn-pri ob-sm" id="ob-add" disabled={nodes.profiles.length >= MAX_NODES} onclick={() => open("")}>{@html ico("plus", 15, 1.7)}{t.obAdd}</button>
      </div>
    {/if}
  </div>
  <!-- The route: your device ┄ the server ┄ the outbound in use ┄ the internet, the dashes flowing right. -->
  <div class="route" class:on={!!active} aria-hidden="true">
    <span class="stop">{@html ico("device", 15)}<span class="lbl l">{t.routeYou}</span></span>
    <i></i>
    <span class="stop">{@html ico("server", 15)}<span class="lbl c">{t.routeServer}</span></span>
    <i></i>
    {#if !nodes.profiles.length}
      <span class="stop add">{@html ico("plus", 16, 1.7)}<span class="lbl c">{t.routeNode}</span></span>
    {:else}
      {#key nodes.active}
        <span class="pill" class:node={!!active}><span>{active ? active.name : t.obDefault}</span><span class="lbl c">{t.obCurrent}</span></span>
      {/key}
    {/if}
    <i></i>
    <span class="stop">{@html ico("globe", 15)}<span class="lbl r">{t.routeNet}</span></span>
  </div>
  <div class="obv-body">
    <div class="obl" id="ob-list" role="radiogroup" aria-label={t.obTitle} bind:this={list}>
      {@render item(null)}
      {#each nodes.profiles as p (p.id)}{@render item(p)}{/each}
      {#if !nodes.profiles.length}<div class="obl-empty">{@html ico("nodeAdd", 18)}<p>{t.obListHint}</p></div>{/if}
    </div>
    <form class="obe" id="ob-form" novalidate autocomplete="off" hidden={editing === null} bind:this={form} onsubmit={submit}
      onkeydown={(e) => { if (e.key === "Escape" && !selOpen) { e.preventDefault(); close(false); } }}>
      <div class="obe-hd"><h3 id="ob-form-title">{editing ? t.obEditTitle : t.obNewTitle}</h3><button type="button" class="toast-x" id="ob-close" aria-label={t.obCancel} onclick={() => close(false)}>{@html XIcon}</button></div>
      <div class="obe-imp">
        <input id="ob-import" placeholder={t.obImportPh} autocomplete="off" spellcheck="false" data-1p-ignore bind:value={importText} bind:this={importInput}
          onkeydown={(e) => { if (e.key === "Enter") { e.preventDefault(); runImport(); } }}
          onpaste={() => setTimeout(() => { if (parseSS(importText)) runImport(); })} />
        <button type="button" class="chip" id="ob-import-btn" onclick={runImport}>{t.obImport}</button>
      </div>
      <div class="group">
        <label class="row"><span>{t.obName}</span><input name="name" maxlength="40" placeholder={t.obNamePh} autocomplete="off" spellcheck="false" data-1p-ignore bind:value={v.name} bind:this={nameInput} /></label>
        <label class="row"><span>{t.server}</span><input name="server" placeholder={t.hostPlaceholder} autocomplete="off" spellcheck="false" data-1p-ignore aria-invalid={invalidField("host")} bind:value={v.server} oninput={() => (st.test = "idle")} /></label>
        <label class="row"><span>{t.port}</span><input name="server_port" placeholder={t.portPlaceholder} inputmode="numeric" autocomplete="off" data-1p-ignore aria-invalid={invalidField("port")} bind:value={v.server_port} oninput={() => (st.test = "idle")} /></label>
        <div class="row"><span>{t.cipher}</span><CipherSelect {methods} bind:value={v.method} bind:open={selOpen} bind:this={select} onchange={() => {}} /></div>
        <label class="row"><span>{t.password}</span><span class="pw"><input id="pw" type={showPw ? "text" : "password"} name="password" placeholder={t.passwordPlaceholder} autocomplete="off" data-1p-ignore aria-invalid={invalidField("password")} bind:value={v.password} /><button type="button" class="chip" id="pw-toggle" hidden={!v.password} onclick={(e) => { e.preventDefault(); showPw = !showPw; }}>{showPw ? t.hide : t.show}</button></span></label>
      </div>
      <div class="group">
        <label class="row sw"><span class="sw-t"><span>{t.mux}</span><span class="hint">{t.muxHint}</span></span><input type="checkbox" name="mux" value="true" role="switch" bind:checked={v.mux} /><i class="switch"></i></label>
        <label class="row sw"><span class="sw-t"><span>{t.padding}</span><span class="hint">{t.paddingHint}</span></span><input type="checkbox" name="padding" value="true" role="switch" bind:checked={v.padding} /><i class="switch"></i></label>
      </div>
      <div class="obe-ft">
        <span class="st {st.test}" id="ob-st" role="status"><i></i><span id="ob-st-text">{#if st.test === "testing"}<span class="shiny" use:shiny>{t.lampTesting}</span>{:else}{status}{/if}{#if st.test === "fail" && st.why}<span class="why"> · {st.why}</span>{/if}</span></span>
        <div class="obe-btns">
          <button type="button" class="btn-sec" id="ob-test" disabled={testing || !(v.server.trim() && v.server_port.trim())} onclick={runTest}>{#if testing}<span class="spin" aria-hidden="true"></span>{/if}{testing ? t.testing : t.test}</button>
          <button type="submit" class="btn-pri" id="ob-save" disabled={saving || (editing !== "" && !dirty)}>{#if saving}<span class="spin" aria-hidden="true"></span>{/if}{saving ? t.saving : t.save}</button>
        </div>
      </div>
    </form>
    {#if editing === null}
      {#if !nodes.profiles.length}
        <section class="ob-guide" id="ob-hint" aria-labelledby="ob-guide-h">
          <div class="ob-guide-top">
            <div><h3 id="ob-guide-h">{t.obEmptyTitle}</h3><p>{t.obEmptySub}</p></div>
            <form class="ob-paste" class:bad={guideBad} onsubmit={(e) => { e.preventDefault(); guideImport(); }}>
              <div class="ob-paste-box">
                {@html ico("link", 17)}
                <input placeholder={t.obPasteLink} aria-label={t.obPasteLink} aria-invalid={guideBad} autocomplete="off" spellcheck="false" data-1p-ignore
                  bind:value={guideLink} bind:this={guideInput} oninput={() => (guideBad = false)}
                  onpaste={() => setTimeout(() => { if (parseSS(guideLink)) guideImport(); })} />
                <button type="submit" class="btn-pri">{t.obImport}</button>
              </div>
              <p class:err={guideBad}>{guideBad ? t.obImportBad : t.obPasteHint}</p>
            </form>
          </div>
          <div class="ob-guide-ft">
            <span>{t.obManualHint}</span>
            <button type="button" class="btn-sec ob-sm" onclick={() => open("")}>{@html ico("edit", 15)}{t.obManual}</button>
          </div>
        </section>
      {:else}
        <section class="ob-sum" id="ob-hint" aria-labelledby="ob-sum-h">
          <div class="ob-sum-hd">
            <span>{t.obCurrent}</span>
            <h3 id="ob-sum-h">{active ? active.name : t.obDefault}</h3>
            {#if !active}<p>{t.obDefaultSub}</p>{/if}
          </div>
          {#if active}
            <dl>
              <div><dt>{t.obAddress}</dt><dd class="num">{active.server}:{active.server_port}</dd></div>
              <div><dt>{t.cipher}</dt><dd class="num">{active.method}</dd></div>
              <div><dt>{t.obLastTest}</dt><dd>
                {#if activeLat?.busy}<span class="spin"></span>
                {:else if activeLat?.err}<span class="obp-lat poor" title={activeLat.err}>{t.obFail}</span>
                {:else if activeLat && activeLat.ms != null}<span class="obp-lat {tone(activeLat.ms)}">{activeLat.ms} ms</span>
                {:else}<span class="muted">{t.obNever}</span>{/if}
              </dd></div>
            </dl>
            <div class="ob-sum-btns">
              <button type="button" class="btn-sec ob-sm" disabled={!!activeLat?.busy} onclick={() => testOne(active)}>{@html ico("speed", 15)}{t.obTest}</button>
              <button type="button" class="btn-sec ob-sm" onclick={() => open(active.id)}>{@html ico("edit", 15)}{t.obEdit}</button>
            </div>
          {/if}
          <p class="ob-sum-ft">{t.obHint}</p>
        </section>
      {/if}
    {/if}
  </div>
  {#if splits}<SplitsPanel />{/if}
</section>
