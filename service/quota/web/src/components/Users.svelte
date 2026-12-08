<script lang="ts">
  // Every user, for admins, each with a reset.
  import type { PageUser, ServerCycle } from "../lib/types";
  import { post, refresh, tr } from "../lib/state.svelte";
  import { toast } from "../lib/toast.svelte";
  import { ask } from "../lib/ask.svelte";
  import UserWeek from "./UserWeek.svelte";
  let { users, server }: { users: PageUser[]; server: ServerCycle | null } = $props();
  const t = $derived(tr());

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

<div class="users">
  {#if server}
    <section class="srv">
      <div class="sec-hd"><h2>{t.serverCycle}</h2><span class="sec-sub">{t.serverReset(server.day, server.m, server.d, server.left)}</span></div>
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
  <span class="sec-title">{t.allUsers}</span>
  <div class="group">
    {#each users as u (u.tag + "/" + u.name)}
      <div class="urow">
        <div class="u-name">
          <span class="u-user">{u.name}</span><span class="tag">{u.tag}</span>
          {#if u.blocked}<span class="u-blk">{t.blocked}</span>{/if}
          {#if u.validUntil}<span class="u-exp" class:bad={u.expired}>{u.expired ? t.expiredOn(u.validUntil) : t.validTo(u.validUntil)}</span>{/if}
          {#if u.conns}<span class="u-cx">{t.cxCount(u.conns)}</span>{/if}
        </div>
        <div class="u-usage"><span class="num">{u.used} / {u.quota}</span><div class="u-bar" style="--p:{u.p}%;--pu:{u.pu}%"><i></i></div></div>
        {#if u.week}<UserWeek week={u.week} sum={u.weekSum || ""} name={u.name} />{/if}
        <form class="u-reset" method="post" action="/quota/reset" onsubmit={(e) => reset(e, u)}>
          <input type="hidden" name="tag" value={u.tag} /><input type="hidden" name="name" value={u.name} />
          <button type="submit" class="chip">{t.reset}</button>
        </form>
      </div>
    {/each}
  </div>
</div>
