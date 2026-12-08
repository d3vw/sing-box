/**
 * Carried over from the 流量面板 design project (lib/textParticles.ts) as it is.
 *
 * 文字粒子化过渡（切换中英文用）：页面上看得见的字先碎成小颗粒散开，新的字再由颗粒聚回来，
 * 像一圈波纹从点的那个按钮往外推。
 *
 * 做法：盖一张全屏画布。把视口里每段文字按它在页面上的位置、字体、颜色原样画到一张离屏画布上，
 * 隔几个像素取一个有字的点当颗粒；页面上真正的字先设成透明（只动字的填充色，图标、边框、图表都不受影响）。
 * 换语言前后各取一次：点下去时先切过去量好新字的位置，马上切回来，等旧字都开始散了再真正切过去
 * ——不然两种语言排版不一样（手机上尤其明显），框已经挪到新位置，旧字还留在老地方。
 * 波纹没到的地方直接贴旧字那张图，到了就换成颗粒朝四面八方散开；
 * 真正切过去的那一下，跟着挪位置的框、图表、图标从原来的地方滑到新的地方（glide）。
 * 稍后第二圈波纹推过去，新字的颗粒从四面八方聚拢，快聚好时清晰的新字在原地淡出来、颗粒同时缩没。播完撤掉画布，把字还回去。
 *
 * 减少动态效果、画布不可用或中途出错时，直接切换，不播动画。
 */

type Rect = { l: number; t: number; r: number; b: number };
type Shot = { bmp: HTMLCanvasElement; x: Float32Array; y: Float32Array; tint: Uint16Array; tints: string[]; step: number };

/** 颗粒最多这么多个：再多就把取样间隔放大 */
const MAX = 15000;
const OUT_SWEEP = 240;
const OUT_LIFE = 440;
const IN_START = 280;
const IN_SWEEP = 240;
const IN_LIFE = 500;
const JITTER = 90;
/** 新字的颗粒飞到一半多，清晰的字就开始在原地淡出来，等最慢的那颗落定正好全显：中间没有一刻是停着的 */
const FADE_AT = IN_LIFE * 0.5;
const FADE_LEN = IN_LIFE - FADE_AT + JITTER;
const TOTAL = IN_START + IN_SWEEP + JITTER + IN_LIFE;
/** 新字的颗粒在清晰的字显到这么多时就已经缩没，不会压在清晰的字上让它看着发粗 */
const GONE = 0.6;

const STRETCH: [number, string, number][] = [
  [56, "ultra-condensed", 50],
  [68, "extra-condensed", 62.5],
  [81, "condensed", 75],
  [93, "semi-condensed", 87.5],
  [106, "normal", 100],
  [118, "semi-expanded", 112.5],
  [137, "expanded", 125],
  [175, "extra-expanded", 150],
  [1e9, "ultra-expanded", 200],
];

/** 正在播的那一次：再点就让它立刻收尾 */
let finishNow: (() => void) | null = null;

/** 把视口里看得见的文字画到一张离屏画布上，再取样成颗粒 */
function shoot(vw: number, vh: number, dpr: number): Shot {
  const bmp = document.createElement("canvas");
  bmp.width = Math.round(vw * dpr);
  bmp.height = Math.round(vh * dpr);
  const g = bmp.getContext("2d", { willReadFrequently: true })!;
  g.scale(dpr, dpr);
  g.textBaseline = "alphabetic";

  const VIEW: Rect = { l: 0, t: 0, r: vw, b: vh };
  const clips = new Map<Element, Rect>();
  /** 这个元素里的东西能露出来的范围：一路往上，和每个会裁剪的祖先求交 */
  const clipOf = (el: Element | null): Rect => {
    if (!el || el === document.documentElement) return VIEW;
    const hit = clips.get(el);
    if (hit) return hit;
    let r = clipOf(el.parentElement);
    const cs = getComputedStyle(el);
    if (cs.overflowX !== "visible" || cs.overflowY !== "visible") {
      const b = el.getBoundingClientRect();
      r = { l: Math.max(r.l, b.left), t: Math.max(r.t, b.top), r: Math.min(r.r, b.right), b: Math.min(r.b, b.bottom) };
    }
    clips.set(el, r);
    return r;
  };

  // sx: how much to widen canvas text so it matches the page. Canvas fontStretch
  // only accepts fixed steps (100%, 112.5%, …); Archivo on the page sits between
  // them (105%, 118%), so the particles would look like a different face when the real text returns.
  type Look = { font: string; stretch: string; color: string; asc: number; desc: number; upper: boolean; sx: number; ls: number } | null;
  const SAMPLE = "0123456789ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz";
  let probe: HTMLSpanElement | null = null;
  const looks = new Map<Element, Look>();
  const lookOf = (el: Element): Look => {
    if (looks.has(el)) return looks.get(el)!;
    let look: Look = null;
    const shown =
      typeof el.checkVisibility !== "function" ||
      el.checkVisibility({ checkOpacity: true, checkVisibilityCSS: true, opacityProperty: true, visibilityProperty: true } as CheckVisibilityOptions);
    if (shown) {
      const cs = getComputedStyle(el);
      const alpha = /rgba?\([^)]*[,/]\s*0(\.0+)?\s*\)$/.test(cs.color);
      if (!alpha && cs.color !== "transparent") {
        const font = `${cs.fontStyle} ${cs.fontWeight} ${cs.fontSize} ${cs.fontFamily}`;
        const pct = parseFloat(cs.fontStretch) || 100;
        const [, stretch, at] = STRETCH.find(([max]) => pct < max)!;
        g.font = font;
        if ("fontStretch" in g) (g as unknown as { fontStretch: string }).fontStretch = stretch;
        const m = g.measureText("国M");
        let sx = 1;
        if (Math.abs(pct - at) > 0.5) {
          // Measure a string at the page's stretch and compare with the nearest canvas step.
          probe ??= document.body.appendChild(Object.assign(document.createElement("span"), { textContent: SAMPLE }));
          probe.style.cssText = `position:fixed;left:-9999px;top:0;visibility:hidden;white-space:pre;letter-spacing:0;font-feature-settings:normal;font-variant-numeric:normal;font:${font};font-stretch:${cs.fontStretch}`;
          sx = probe.getBoundingClientRect().width / g.measureText(SAMPLE).width || 1;
        }
        look = {
          font,
          stretch,
          color: cs.color,
          asc: m.fontBoundingBoxAscent ?? m.actualBoundingBoxAscent,
          desc: m.fontBoundingBoxDescent ?? m.actualBoundingBoxDescent,
          upper: cs.textTransform === "uppercase",
          sx,
          ls: parseFloat(cs.letterSpacing) || 0,
        };
      }
    }
    looks.set(el, look);
    return look;
  };
  const setLook = (look: NonNullable<Look>) => {
    g.font = look.font;
    if ("fontStretch" in g) (g as unknown as { fontStretch: string }).fontStretch = look.stretch;
    g.fillStyle = look.color;
  };
  /** 画一小段：超出能露出来的范围时带上裁剪 */
  const put = (s: string, left: number, top: number, w: number, h: number, look: NonNullable<Look>, clip: Rect) => {
    if (left > clip.r || left + w < clip.l || top > clip.b || top + h < clip.t) return;
    const y = top + (h - (look.asc + look.desc)) / 2 + look.asc;
    const inside = left >= clip.l && left + w <= clip.r && top >= clip.t && top + h <= clip.b;
    if (inside && look.sx === 1) {
      g.fillText(s, left, y);
      return;
    }
    g.save();
    if (!inside) {
      g.beginPath();
      g.rect(clip.l, clip.t, clip.r - clip.l, clip.b - clip.t);
      g.clip();
    }
    if (look.sx === 1) g.fillText(s, left, y);
    else {
      // Scale horizontally to the page width and center in the cell (tabular figures are wider than the glyph; letter-spacing sits after the cell).
      const cw = g.measureText(s).width * look.sx;
      g.translate(left + Math.max(0, w - look.ls - cw) / 2, 0);
      g.scale(look.sx, 1);
      g.fillText(s, 0, y);
    }
    g.restore();
  };

  const range = document.createRange();
  const walker = document.createTreeWalker(document.body, NodeFilter.SHOW_TEXT);
  for (let node = walker.nextNode() as Text | null; node; node = walker.nextNode() as Text | null) {
    const raw = node.data;
    if (!raw.trim()) continue;
    const el = node.parentElement;
    if (!el) continue;
    const look = lookOf(el);
    if (!look) continue;
    range.selectNodeContents(node);
    const box = range.getBoundingClientRect();
    if (!box.width || box.bottom < 0 || box.top > vh || box.right < 0 || box.left > vw) continue;
    const clip = clipOf(el);
    if (clip.r <= clip.l || clip.b <= clip.t) continue;
    setLook(look);
    const text = look.upper ? raw.toUpperCase() : raw;
    // 只占一行、量出来的宽度也对得上：整段一次画。否则（换行了，或者等宽数字、字距让宽度对不上）逐字按各自的位置画
    const rects = range.getClientRects();
    const whole = text.replace(/\s+/g, " ").trim();
    if (look.sx === 1 && rects.length === 1 && Math.abs(g.measureText(whole).width - box.width) < 0.75) {
      put(whole, box.left, box.top, box.width, box.height, look, clip);
      continue;
    }
    for (let i = 0; i < text.length; ) {
      const code = text.codePointAt(i)!;
      const len = code > 0xffff ? 2 : 1;
      const ch = text.slice(i, i + len);
      if (ch.trim()) {
        range.setStart(node, i);
        range.setEnd(node, i + len);
        const r = range.getBoundingClientRect();
        if (r.width) put(ch, r.left, r.top, r.width, r.height, look, clip);
      }
      i += len;
    }
  }

  (probe as HTMLSpanElement | null)?.remove();

  // 输入框里的字不是文本节点：单独画（有内容画内容，没有画占位提示）
  document.querySelectorAll("input").forEach((input) => {
    const s = input.value || input.placeholder;
    if (!s || input.type === "password" || !lookOf(input)) return;
    const cs = getComputedStyle(input);
    const b = input.getBoundingClientRect();
    if (!b.width || b.bottom < 0 || b.top > vh) return;
    const left = b.left + parseFloat(cs.borderLeftWidth) + parseFloat(cs.paddingLeft);
    const right = b.right - parseFloat(cs.borderRightWidth) - parseFloat(cs.paddingRight);
    const outer = clipOf(input);
    const clip = { l: Math.max(outer.l, left), t: outer.t, r: Math.min(outer.r, right), b: outer.b };
    const font = `${cs.fontStyle} ${cs.fontWeight} ${cs.fontSize} ${input.value ? cs.fontFamily : getComputedStyle(input, "::placeholder").fontFamily}`;
    g.font = font;
    const m = g.measureText("国M");
    const look = { font, stretch: "normal", color: input.value ? cs.color : getComputedStyle(input, "::placeholder").color, asc: m.fontBoundingBoxAscent, desc: m.fontBoundingBoxDescent, upper: false, sx: 1, ls: 0 };
    setLook(look);
    put(s, left, b.top, right - left + 4000, b.height, look, clip);
  });

  // 取样：隔 step 个像素看一眼，有字的地方就是一个颗粒；太多就放大间隔重取
  const W = bmp.width;
  const data = g.getImageData(0, 0, W, bmp.height).data;
  let step = 2;
  let xs: number[] = [];
  let ys: number[] = [];
  let cols: number[] = [];
  for (let tries = 0; tries < 4; tries++) {
    xs = [];
    ys = [];
    cols = [];
    for (let y = step / 2; y < vh; y += step) {
      const row = Math.min(bmp.height - 1, Math.round(y * dpr)) * W;
      for (let x = step / 2; x < vw; x += step) {
        const i = (row + Math.min(W - 1, Math.round(x * dpr))) * 4;
        if (data[i + 3]! > 96) {
          xs.push(x);
          ys.push(y);
          cols.push(((data[i]! >> 3) << 10) | ((data[i + 1]! >> 3) << 5) | (data[i + 2]! >> 3));
        }
      }
    }
    if (xs.length <= MAX) break;
    step *= Math.max(1.15, Math.sqrt(xs.length / MAX));
  }
  // 颜色归并成几种，画的时候一种颜色一批
  const index = new Map<number, number>();
  const tints: string[] = [];
  const tint = new Uint16Array(xs.length);
  cols.forEach((c, i) => {
    let k = index.get(c);
    if (k === undefined) {
      k = tints.length;
      index.set(c, k);
      tints.push(`rgb(${((c >> 10) & 31) * 8 + 4},${((c >> 5) & 31) * 8 + 4},${(c & 31) * 8 + 4})`);
    }
    tint[i] = k;
  });
  return { bmp, x: Float32Array.from(xs), y: Float32Array.from(ys), tint, tints, step };
}

const easeOut = (p: number) => 1 - (1 - p) ** 3;

const GLIDE_MS = 460;
const GLIDE_EASE = "cubic-bezier(0.3, 0.7, 0.2, 1)";

/**
 * 执行一次会让排版变掉的更新（apply），视口附近挪了位置的东西从原来的地方滑到新的地方。
 * 两种语言的字宽不一样，换了以后图表、色块、图标、分页下面那条线都会跟着挪几个到几十个像素，一下跳过去很扎眼。
 *
 * 做法：更新前后各量一遍每个元素的位置，差多少就先用 transform 挪回去，再过渡到 0。
 * 祖先已经带着挪过的那一段要扣掉，只补自己相对祖先多挪的；行内元素吃不了 transform，跳过（字这时候本来就是透明的，由画布画）；
 * svg 里面的图形不单独动（坐标系不一样），整张图一起滑。没有子元素的小块（色块、底块）大小变了也顺着缩放过去；
 * 带子元素的框只滑不缩放，不然里面的东西会被拉变形。
 * 用 composite: "add" 叠在元素原有的 transform 上，播完自己消失，不留任何内联样式
 */
function glide(apply: () => void, skip: Element | null) {
  type Box = { el: HTMLElement | SVGSVGElement; l: number; t: number; w: number; h: number };
  const vw = window.innerWidth;
  const vh = window.innerHeight;
  const boxes: Box[] = [];
  const walk = (el: Element) => {
    if (el === skip || !(el instanceof HTMLElement || el instanceof SVGSVGElement)) return;
    const r = el.getBoundingClientRect();
    // 屏幕外面远处的不管；display: contents 这种没有自己的框，但孩子要接着看
    if (r.width && r.height && r.bottom > -200 && r.top < vh + 200 && r.right > -200 && r.left < vw + 200) {
      boxes.push({ el, l: r.left, t: r.top, w: r.width, h: r.height });
    } else if (r.width || r.height) return;
    if (el instanceof HTMLElement) for (const kid of el.children) walk(kid);
  };
  walk(document.body);
  apply();
  // 每个元素实际被带着挪了多少（自己的加上祖先的）：孩子只补差的那一段。boxes 是先祖先后孩子的顺序
  const carried = new Map<Element, { x: number; y: number }>();
  const none = { x: 0, y: 0 };
  for (const { el, l, t, w, h } of boxes) {
    if (!el.isConnected) continue;
    let up = el.parentElement;
    while (up && !carried.has(up)) up = up.parentElement;
    const base = up ? carried.get(up)! : none;
    const r = el.getBoundingClientRect();
    if (!r.width || !r.height || getComputedStyle(el).display === "inline") {
      carried.set(el, base);
      continue;
    }
    const leaf = el.childElementCount === 0;
    const sx = leaf && Math.abs(w - r.width) > 1 ? Math.min(2, Math.max(0.5, w / r.width)) : 1;
    const sy = leaf && Math.abs(h - r.height) > 1 ? Math.min(2, Math.max(0.5, h / r.height)) : 1;
    // 缩放是绕中心的，所以按中心点差多少来挪
    const x = l + w / 2 - (r.left + r.width / 2) - base.x;
    const y = t + h / 2 - (r.top + r.height / 2) - base.y;
    if (Math.abs(x) < 0.5 && Math.abs(y) < 0.5 && sx === 1 && sy === 1) {
      carried.set(el, base);
      continue;
    }
    carried.set(el, { x: base.x + x, y: base.y + y });
    el.animate(
      [{ transform: `translate(${x.toFixed(1)}px, ${y.toFixed(1)}px) scale(${sx.toFixed(3)}, ${sy.toFixed(3)})` }, { transform: "none" }],
      {
        duration: GLIDE_MS,
        easing: GLIDE_EASE,
        composite: "add",
      },
    );
  }
}

/**
 * 带着粒子化过渡执行一次会改掉页面文字的更新。apply 要同步把新的文字渲染出来（用 flushSync），
 * revert 同步换回原来的文字；两个都可以重复调用。
 * origin 是波纹的圆心（视口坐标），默认是当前有焦点的元素
 */
export function particleSwap(apply: () => void, revert: () => void, origin?: { x: number; y: number }) {
  finishNow?.();
  const root = document.documentElement;
  const still = window.matchMedia("(prefers-reduced-motion: reduce)").matches;
  if (still || document.visibilityState !== "visible") {
    apply();
    return;
  }
  let applied = false;
  let canvas: HTMLCanvasElement | null = null;
  let raf = 0;
  const done = () => {
    if (!applied) {
      applied = true;
      apply();
    }
    cancelAnimationFrame(raf);
    canvas?.remove();
    root.style.removeProperty("-webkit-text-fill-color");
    window.removeEventListener("scroll", done, true);
    window.removeEventListener("resize", done);
    if (finishNow === done) finishNow = null;
  };
  try {
    const vw = window.innerWidth;
    const vh = window.innerHeight;
    const dpr = Math.min(window.devicePixelRatio || 1, 2);
    const from = document.activeElement && document.activeElement !== document.body ? document.activeElement.getBoundingClientRect() : null;
    const ox = origin?.x ?? (from ? from.left + from.width / 2 : vw);
    const oy = origin?.y ?? (from ? from.top + from.height / 2 : 0);
    const reach = Math.hypot(Math.max(ox, vw - ox), Math.max(oy, vh - oy));

    const a = shoot(vw, vh, dpr);
    root.style.setProperty("-webkit-text-fill-color", "transparent");
    apply();
    const b = shoot(vw, vh, dpr);
    revert();

    // 每个颗粒：离圆心多远（决定什么时候轮到它）、往哪飞多远
    const plan = (s: Shot, inward: boolean) => {
      const n = s.x.length;
      const delay = new Float32Array(n);
      const dx = new Float32Array(n);
      const dy = new Float32Array(n);
      const dist = new Float32Array(n);
      for (let i = 0; i < n; i++) {
        const rx = s.x[i]! - ox;
        const ry = s.y[i]! - oy;
        const d = Math.hypot(rx, ry);
        dist[i] = d;
        delay[i] = (d / reach) * (inward ? IN_SWEEP : OUT_SWEEP) + Math.random() * JITTER + (inward ? IN_START : 0);
        // 每颗朝自己的方向飞：四面八方都有，远近也不一样
        const ang = Math.random() * Math.PI * 2;
        const far = 10 + Math.random() ** 1.6 * 54;
        dx[i] = Math.cos(ang) * far;
        dy[i] = Math.sin(ang) * far;
      }
      return { delay, dx, dy, dist };
    };
    const pa = plan(a, false);
    const pb = plan(b, true);

    canvas = document.createElement("canvas");
    canvas.width = Math.round(vw * dpr);
    canvas.height = Math.round(vh * dpr);
    canvas.setAttribute("aria-hidden", "true");
    canvas.style.cssText = `position:fixed;left:0;top:0;width:${vw}px;height:${vh}px;pointer-events:none;z-index:2147483646`;
    const ctx = canvas.getContext("2d")!;
    ctx.scale(dpr, dpr);
    document.body.appendChild(canvas);

    const fadeBand = (FADE_LEN / IN_SWEEP) * reach;
    const start = performance.now();
    const frame = (now: number) => {
      try {
        draw(Math.max(0, now - start));
      } catch {
        done();
      }
    };
    const draw = (t: number) => {
      if (t >= TOTAL) {
        done();
        return;
      }
      // 旧字都开始散了，这时候才真正换成新的文字；框、图表、图标这些跟着挪位置的东西滑过去，不是一下跳过去
      if (!applied && t >= IN_START) {
        applied = true;
        glide(apply, canvas);
      }
      ctx.clearRect(0, 0, vw, vh);

      // 新字那张图：离圆心 fadeOuter 以外还没开始显，往里 fadeBand 这么宽的一圈由淡到实。
      // 最先画，因为下面这个遮罩会作用在画布上已有的所有东西上
      const fadeOuter = ((t - IN_START - FADE_AT) / IN_SWEEP) * reach;
      if (fadeOuter > 0) {
        ctx.drawImage(b.bmp, 0, 0, vw, vh);
        const inner = fadeOuter - fadeBand;
        const mask = ctx.createRadialGradient(ox, oy, Math.max(0, inner), ox, oy, fadeOuter);
        mask.addColorStop(0, `rgba(0,0,0,${inner >= 0 ? 1 : fadeOuter / fadeBand})`);
        mask.addColorStop(1, "rgba(0,0,0,0)");
        ctx.globalCompositeOperation = "destination-in";
        ctx.fillStyle = mask;
        ctx.fillRect(0, 0, vw, vh);
        ctx.globalCompositeOperation = "source-over";
      }

      // 旧字：波纹还没到的地方（圆外）原样贴图
      const frontA = (t / OUT_SWEEP) * reach;
      if (frontA < reach) {
        ctx.save();
        ctx.beginPath();
        ctx.rect(0, 0, vw, vh);
        ctx.arc(ox, oy, frontA, 0, Math.PI * 2, true);
        ctx.clip("evenodd");
        ctx.drawImage(a.bmp, 0, 0, vw, vh);
        ctx.restore();
      }
      // 旧字的颗粒：轮到了就散开、缩小
      if (t < OUT_SWEEP + JITTER + OUT_LIFE) {
        const paths = a.tints.map(() => new Path2D());
        for (let i = 0; i < a.x.length; i++) {
          if (pa.dist[i]! > frontA) continue;
          const p = (t - pa.delay[i]!) / OUT_LIFE;
          if (p >= 1) continue;
          const e = p <= 0 ? 0 : easeOut(p);
          const size = a.step * (p <= 0 ? 1 : 1 - p * p) * 1.05;
          paths[a.tint[i]!]!.rect(a.x[i]! + pa.dx[i]! * e - size / 2, a.y[i]! + pa.dy[i]! * e - size / 2, size, size);
        }
        paths.forEach((path, k) => {
          ctx.fillStyle = a.tints[k]!;
          ctx.fill(path);
        });
      }

      // 新字的颗粒：从四周聚拢、长大；清晰的字淡出来的时候跟着缩没
      if (t > IN_START) {
        const paths = b.tints.map(() => new Path2D());
        for (let i = 0; i < b.x.length; i++) {
          const shown = (fadeOuter - pb.dist[i]!) / fadeBand / GONE;
          if (shown >= 1) continue;
          const p = (t - pb.delay[i]!) / IN_LIFE;
          if (p <= 0) continue;
          const q = p >= 1 ? 1 : p;
          const e = 1 - easeOut(q);
          const size = b.step * Math.min(1, q * 1.5) * (shown <= 0 ? 1 : (1 - shown) ** 2) * 1.05;
          paths[b.tint[i]!]!.rect(b.x[i]! + pb.dx[i]! * e - size / 2, b.y[i]! + pb.dy[i]! * e - size / 2, size, size);
        }
        paths.forEach((path, k) => {
          ctx.fillStyle = b.tints[k]!;
          ctx.fill(path);
        });
      }
      raf = requestAnimationFrame(frame);
    };
    finishNow = done;
    // 滚动或改窗口大小时画布上的位置就对不上了：直接收尾
    window.addEventListener("scroll", done, true);
    window.addEventListener("resize", done);
    raf = requestAnimationFrame(frame);
  } catch {
    done();
  }
}
