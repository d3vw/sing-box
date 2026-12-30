// The page data the portal serves, as built by buildPage in ../../portal_page.go.

export type Tone = "ok" | "warn" | "err";

export interface PageUser {
  tag: string;
  name: string;
  blocked: boolean;
  remain: string;
  up: string;
  down: string;
  used: string;
  quota: string;
  usedPct: string;
  /** Where the ruler points, in percent of the quota. */
  p: number;
  /** The upload part of p. */
  pu: number;
  ticks: string[];
  tone: Tone;
  validUntil?: string;
  expired?: boolean;
  conns: number;
  /** Usage on each of the last 7 days, oldest first; admins only. */
  week?: WeekDay[];
  /** Those seven days added up. */
  weekSum?: string;
}

export interface WeekDay {
  m: number;
  d: number;
  /** Weekday, 0 is Sunday. */
  w: number;
  /** 0 is today. */
  ago: number;
  used: string;
  /** Bar height in percent of this user's busiest day. */
  h: number;
}

export interface Reset {
  m: number;
  d: number;
  left: number;
}

export interface Expiry {
  y: number;
  m: number;
  d: number;
  left: number;
  tone: Tone;
}

export type MonthDay = [number, number];

export interface Forecast {
  tone: Tone;
  /** Chance to run out before the end, 0–1. */
  p: number;
  left: string;
  range: string;
  perDay: string;
  /** Where the ruler's pointer likely ends up, in percent of the quota; 100 when it runs out. */
  pos: number;
  end: "reset" | "expiry";
  from: MonthDay | null;
  to: MonthDay | null;
}

export interface Bar {
  v: string;
  m: number;
  d: number;
  w: number;
  ago: number;
  hot: boolean;
  over?: string;
  /** Height in percent of the chart. */
  h: number;
}

export interface Daily {
  bars: Bar[];
  days: number;
  avg: string;
  avgPos: number;
  peak: number;
  peakValue: string;
  today: string;
  budget: string;
  budgetPos: number;
  over: number;
  first: string;
  mid: string;
}

export interface HeatCell {
  v: string;
  sh?: string;
  t?: number;
  f?: boolean;
}

export interface HeatRow {
  w: number;
  today: boolean;
  cells: HeatCell[];
}

export interface Slot {
  s: number;
  cur?: boolean;
  pk?: boolean;
}

export interface Insight {
  lo: number;
  hi: number;
  range: string;
  share: number;
}

export interface Heat {
  rows: HeatRow[];
  slots: Slot[];
  insight: Insight | null;
}

export interface Subscription {
  uri: string;
  qr?: string;
}

export interface Profile {
  id: string;
  name: string;
  server: string;
  server_port: number;
  method: string;
  password: string;
  mux?: boolean;
  padding?: boolean;
}

export interface Profiles {
  active: string;
  profiles: Profile[];
}

export interface Outbound extends Profiles {
  methods: string[];
  /** The portal names split groups; the tab shows how the traffic splits. */
  splits?: boolean;
}

export interface PageData {
  title: string;
  self: PageUser | null;
  reset: Reset | null;
  expiry: Expiry | null;
  forecast: Forecast | null;
  /** Where the ruler's pointer would be had the quota been used evenly since the cycle began, in percent. */
  pace: number | null;
  daily: Daily | null;
  heat: Heat | null;
  vs: number | null;
  subscription: Subscription | null;
  outbound: Outbound | null;
  conns: { active: number; closed: number } | null;
  users: PageUser[] | null;
  /** Whole-server usage of the current reset cycle; admins only. */
  server?: ServerCycle | null;
}

export interface ServerCycle {
  /** Reset day of the month. */
  day: number;
  /** Next reset. */
  m: number;
  d: number;
  left: number;
  /** Cycle start. */
  sm: number;
  sd: number;
  used: string;
  projected?: string;
  more?: string;
  perDay?: string;
}

export interface ConnRecord {
  id: string;
  network: string;
  protocol?: string;
  host: string;
  dest: string;
  outbound?: string;
  rule?: string;
  /** The split group the connection falls in, none when absent. */
  group?: string;
  upload: number;
  download: number;
  created_at: number;
  closed_at?: number;
  active: boolean;
}

export interface ConnSnapshot {
  now: number;
  active_count: number;
  closed_total: number;
  upload: number;
  download: number;
  active?: ConnRecord[];
  closed?: ConnRecord[];
}
