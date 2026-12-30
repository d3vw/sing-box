# Quota portal dashboard

The page the `quota-portal` outbound serves (http://6.6.6.6 by default), as a
Svelte 5 app. It builds into one page, `../ui/index.html`, with the script
and styles inlined, beside the files in `public/` it links to (the Archivo
number font, icons, the manifest). `portal_page.go` embeds `../ui` and
serves the page with the page data inlined. The build output is committed, so building sing-box needs no Node.js; rebuild it
after changing anything here:

    make quota_portal        # from the repository root
    # or: npm ci && npm run build

`npm run dev` serves the app with hot reload and proxies the portal's
endpoints to a live portal: http://6.6.6.6, reachable while this machine's
traffic goes through the sing-box server, or `QUOTA_PORTAL=http://host:port`.
Without inlined data the app fetches it from `/quota/api/page`.

- `src/lib/state.svelte.ts`: page data, refresh, theme and language
- `src/lib/i18n.ts`: the Chinese and English text
- `src/lib/nq.svelte.ts`, `conns.svelte.ts`, `outbound.svelte.ts`: the
  network quality test, live connections and the outbound tab's nodes
- `src/app.css`: the styles, global and unscoped
- `src/components/Counter.svelte`: the rolling remaining figure
- `src/components/Tabs.svelte`: the page tabs in the header; `NqPanel.svelte`:
  the network quality test at the top of the connections tab
- `src/components/Users.svelte`: the users tab, for admins only
- `src/lib/icons.ts`: `ico()` draws the HugeIcons Stroke Rounded icons in
  `src/lib/hugeicons.ts`, copied from `@hugeicons/core-free-icons`

The look follows the 流量面板 design project (Next.js, mock data): its
color tokens, sizes and motion are carried over as they are.

The `go.mod` here only keeps the go tool out of `node_modules`.

## Split groups (我的分流)

With `split_groups` on the `quota-portal` outbound, the outbound tab shows
each member how their traffic splits today: per group the traffic, the
outbounds it left through, the recent hosts, and a box that tells which
group a domain falls in (`GET /outbound/splits`, `/outbound/splits/lookup?host=`).

```jsonc
{
  "type": "quota-portal",
  "member_outbound_config_directory": "/etc/sing-box",
  "split_groups": [
    { "id": "ai", "name": "AI", "icon": "ai", "rule_set": ["geosite-openai", "geosite-anthropic"] },
    { "id": "youtube", "name": "YouTube", "icon": "youtube", "rule_set": "geosite-youtube" }
  ]
}
```

A connection falls in the first group whose rule-sets match it, else in
"Other". The groups only label traffic; the route rules alone decide where
it goes. The rule-sets must be declared under `route.rule_set`, but no route
rule needs to use them. Counts start at 00:00 Beijing time and are kept in
memory. Icons: `ai youtube video film tv music game chat telegram tiktok
github google apple shop cloud shield mail crypto layers`; anything else
gets `layers`.
