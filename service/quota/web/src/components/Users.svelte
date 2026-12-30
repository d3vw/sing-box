<script lang="ts">
  // The users tab, for admins: the server's cycle, then a card per user with
  // a reset.
  import type { PageUser, ServerCycle } from "../lib/types";
  import { post, refresh, tr } from "../lib/state.svelte";
  import { toast } from "../lib/toast.svelte";
  import { ask } from "../lib/ask.svelte";
  import { ico } from "../lib/icons";
  import UserWeek from "./UserWeek.svelte";
  let { users, server }: { users: PageUser[]; server: ServerCycle | null } = $props();
  const t = $derived(tr());
  const over = $derived(users.filter((u) => u.blocked).length);

  async function reset(e: SubmitEvent, u: PageUser) {
    e.preventDefault();
    if (!(await ask({ title: t.resetConfirm, ok: t.reset, danger: true }))) return;
    try {
      const r = await post("/quota/reset", new URLSearchParams({ tag: u.tag, name: u.name }));
      if (!r.ok) {
        toast({ tone: "err", title: t.requestFailed, body: r.j.error });
        return;
      }
      toast({ tone: "ok", title: t.resetDone(u.name) });
      refresh();
    } catch {
      toast({ tone: "err", title: t.requestFailed });
    }
  }
</script>

<section class="cxv" id="us">
  <div class="cxv-hd">
    <div class="cxv-ttl"><h2>{t.vtUsers}</h2></div>
    <p class="cxv-sums"><span>{t.usersCount(users.length)}</span>{#if over}<span class="us-over">{t.usersOver(over)}</span>{/if}</p>
  </div>
  {#if server}
    <section class="srv">
      <div class="sec-hd"><h3>{@html ico("server", 14, 1.5)}{t.serverCycle}</h3><span class="sec-sub">{t.serverReset(server.day, server.m, server.d, server.left)}</span></div>
      <div class="stats">
        <div class="stat"><span class="stat-l">{t.serverUsed}</span><span class="stat-v"><b>{server.used}</b><span>{t.serverSince(server.sm, server.sd)}</span></span></div>
        <div class="stat"><span class="stat-l">{t.serverProjected}</span>
          {#if server.projected}
            <span class="stat-v"><b>{server.projected}</b><span>{t.serverMore(server.more || "", server.perDay || "")}</span></span>
          {:else}
            <span class="stat-v"><b>—</b><span>{t.serverEarly}</span></span>
          {/if}
        </div>
      </div>
    </section>
  {/if}
  <ul class="us-list">
    {#each users as u (u.tag + "/" + u.name)}
      <li class="us-card" class:bad={u.blocked || u.expired} class:near={u.p >= 80}>
        <div class="u-name">
          <b class="u-user" title={u.name}>{u.name}</b><span class="tag">{u.tag}</span>
          {#if u.blocked}<span class="u-blk">{t.blocked}</span>{/if}
        </div>
        <div class="u-usage">
          <span class="u-fig"><b>{u.used}</b><span>/ {u.quota}</span><span class="u-pct">{u.usedPct}%</span></span>
          <div class="u-bar" style="--p:{u.p}%"><i></i></div>
        </div>
        {#if u.week}<UserWeek week={u.week} sum={u.weekSum || ""} name={u.name} />{/if}
        <div class="u-ft">
          <span class="u-meta">
            <span>{t.cxCount(u.conns)}</span>
            {#if u.validUntil}<span class:bad={u.expired}>{u.expired ? t.expiredOn(u.validUntil) : t.validTo(u.validUntil)}</span>{/if}
          </span>
          <form method="post" action="/quota/reset" onsubmit={(e) => reset(e, u)}>
            <input type="hidden" name="tag" value={u.tag} /><input type="hidden" name="name" value={u.name} />
            <button type="submit" class="chip" aria-label={t.reset + " " + u.name}>{t.reset}</button>
          </form>
        </div>
      </li>
    {/each}
  </ul>
</section>
