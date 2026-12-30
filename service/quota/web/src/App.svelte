<script lang="ts">
  import { flushSync, onMount } from "svelte";
  import { page, reduced, refresh, tr, ui, type View } from "./lib/state.svelte";
  import { conns, startConns, want } from "./lib/conns.svelte";
  import { findNode, nodes, setNodes } from "./lib/outbound.svelte";
  import Header from "./components/Header.svelte";
  import MainView from "./components/MainView.svelte";
  import OutboundView from "./components/OutboundView.svelte";
  import ConnectionsView from "./components/ConnectionsView.svelte";
  import Tabs from "./components/Tabs.svelte";
  import Toasts from "./components/Toasts.svelte";
  import AskDialog from "./components/AskDialog.svelte";
  import Users from "./components/Users.svelte";

  const t = $derived(tr());
  const data = $derived(page.data);
  const root = document.documentElement;

  // The page has tabs: traffic, outbound, connections and, for admins, users,
  // each only where the portal offers it. #outbound, #connections and #users
  // in the address open them directly.
  const hashes: Partial<Record<View, string>> = { ob: "#outbound", cx: "#connections", us: "#users" };
  const users = $derived(!!data?.users?.length || !!data?.server);
  // An admin without a quota of their own has no traffic page.
  const home = $derived<View>(data && !data.self && users ? "us" : "main");
  const has = (v: View) => (v === "main" && home === "main") || (v === "us" && users) || (v === "ob" && !!data?.outbound) || (v === "cx" && !!data?.conns);
  function fromHash(): View {
    for (const [k, h] of Object.entries(hashes)) if (location.hash === h) return k as View;
    return "main";
  }
  function show(v: View, push: boolean) {
    if (!has(v)) v = home;
    swap(v);
    if (push) {
      try {
        history.replaceState(null, "", hashes[v] || location.pathname + location.search);
      } catch {}
    }
  }
  // Switching tabs, the card stays where it is: its height eases to the new
  // page's and the content slides in from the side of the tab picked, from
  // the right going right, from the left going back. A phone has no card,
  // only the slide; scrolled far down, it lands at the top of the new page.
  const ORDER: View[] = ["main", "ob", "cx", "us"];
  const EASE = "cubic-bezier(.2,.7,.2,1)";
  let resize: Animation | null = null;
  const cardOf = (v: View) => document.querySelector<HTMLElement>(`#view-${v} > *`);
  function swap(v: View) {
    const prev = ui.view;
    if (v === prev) return;
    // The traffic page's entry animation plays once, not on every return.
    if (prev === "main") root.classList.remove("intro");
    // Mid-way through the last switch, start from the height seen now.
    const from = cardOf(prev)?.offsetHeight || 0;
    resize?.cancel();
    resize = null;
    flushSync(() => (ui.view = v));
    for (const k of Object.keys(hashes)) root.classList.toggle("on-" + k, v === k);
    const card = cardOf(v);
    if (reduced || !card?.animate) return;
    const dx = ORDER.indexOf(v) > ORDER.indexOf(prev) ? 20 : -20;
    for (const kid of card.children) {
      (kid as HTMLElement).animate([{ opacity: 0, translate: dx + "px 0" }, { opacity: 1, translate: "0 0" }], { duration: 380, easing: EASE, fill: "backwards" });
    }
    if (matchMedia("(max-width:767px)").matches) {
      const head = document.querySelector<HTMLElement>(".hd-top")?.offsetHeight || 0;
      if (head && scrollY > head) scrollTo({ top: head });
      return;
    }
    const to = card.offsetHeight;
    if (!from || Math.abs(from - to) < 2) return;
    const a = card.animate([{ height: from + "px", overflow: "hidden" }, { height: to + "px", overflow: "hidden" }],
      { duration: Math.min(420, 220 + Math.abs(from - to) * 0.35), easing: "cubic-bezier(.3,.7,.2,1)" });
    resize = a;
    a.onfinish = a.oncancel = () => {
      if (resize === a) resize = null;
    };
  }
  ui.view = fromHash();
  $effect(() => {
    if (data && !has(ui.view)) ui.view = home;
  });
  $effect(() => {
    for (const [k] of Object.entries(hashes)) root.classList.toggle("on-" + k, ui.view === k);
    want();
  });

  $effect(() => {
    document.title = (data?.title ? data.title + " — " : "") + t.title;
  });
  // The outbound tab keeps its nodes between refreshes; a refresh brings in
  // changes made elsewhere.
  $effect(() => {
    if (data?.outbound) setNodes(data.outbound);
  });
  $effect(() => {
    if (data?.conns) startConns();
  });
  const activeNode = $derived(findNode(nodes.active));

  onMount(() => {
    if (!page.data) refresh();
    // Opening the page, the sections of the tab shown rise in one after another.
    if (!reduced) {
      document.querySelectorAll<HTMLElement>(`#view-${ui.view} :is(.main, .cxv) > *`).forEach((el, i) => {
        el.animate([{ opacity: 0, translate: "0 14px" }, { opacity: 1, translate: "0 0" }], { duration: 520, delay: i * 70, easing: EASE, fill: "backwards" });
      });
    }
    // Chrome loads a page out of sight while its address is still being typed,
    // and a link can open in a background tab: the entry waits to be seen.
    if (document.hidden) {
      const entry = document.getAnimations();
      for (const a of entry) a.pause();
      document.addEventListener("visibilitychange", () => entry.forEach((a) => a.play()), { once: true });
    }
    const onHash = () => show(fromHash(), false);
    window.addEventListener("hashchange", onHash);
    // Refresh every minute, and the "updated n min ago" lines every 15 seconds.
    // Neither runs while the tab is in the background.
    const visible = () => !document.hidden;
    const data = setInterval(() => {
      if (visible()) refresh();
    }, 60000);
    const clock = setInterval(() => {
      if (visible()) ui.now = Date.now();
    }, 15000);
    const onVisible = () => {
      if (!visible()) return;
      ui.now = Date.now();
      if (page.stale || Date.now() - page.loadedAt > 60000) refresh();
    };
    document.addEventListener("visibilitychange", onVisible);
    return () => {
      window.removeEventListener("hashchange", onHash);
      document.removeEventListener("visibilitychange", onVisible);
      clearInterval(data);
      clearInterval(clock);
    };
  });
</script>

<div class="shell"><div class="pg">
  {#if data && (data.outbound || data.conns || (users && home === "main"))}
    <Header self={data.self} sub={data.subscription}>
      {#snippet tabs()}
        <Tabs value={ui.view} onpick={(v) => show(v, true)} items={[
          ...(home === "main" ? [{ v: "main" as View, icon: "traffic" as const, label: t.vtMain }] : []),
          ...(data.outbound ? [{ v: "ob" as View, icon: "route" as const, label: t.vtOut, badge: activeNode ? activeNode.name : t.obDefault }] : []),
          ...(data.conns ? [{ v: "cx" as View, icon: "conns" as const, label: t.vtConns, badge: conns.snap ? conns.snap.active_count : data.conns.active }] : []),
          ...(users ? [{ v: "us" as View, icon: "users" as const, label: t.vtUsers }] : []),
        ]} />
      {/snippet}
    </Header>
  {:else}
    <Header self={data?.self ?? null} sub={data?.subscription ?? null} />
  {/if}
  {#if data}
    <div class="view" id="view-main" role="tabpanel" aria-labelledby="tab-main">
      {#if !data.self && !data.users?.length}<div class="msg"><div class="card">{t.noQuota}</div></div>{/if}
      {#if data.self}<MainView {data} self={data.self} />{/if}
    </div>
    {#if data.outbound}
      <div class="view" id="view-ob" role="tabpanel" aria-labelledby="tab-ob"><OutboundView methods={data.outbound.methods} splits={!!data.outbound.splits} /></div>
    {/if}
    {#if data.conns}
      <div class="view" id="view-cx" role="tabpanel" aria-labelledby="tab-cx"><ConnectionsView initial={data.conns} nqKey={data.self ? data.self.tag + "/" + data.self.name : null} /></div>
    {/if}
    {#if users}
      <div class="view" id="view-us" role="tabpanel" aria-labelledby="tab-us"><Users users={data.users ?? []} server={data.server ?? null} /></div>
    {/if}
  {/if}
</div></div>
<Toasts />
<AskDialog />
