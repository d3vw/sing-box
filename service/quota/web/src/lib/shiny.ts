// Waiting text: a highlight sweeps across it. Stops while the span is off
// screen, and while the document is in the background. Reduced motion leaves
// the text alone.

const SWEEP_MS = 1500;
const PAUSE_MS = 350;
const ANGLE = 110;
const HALF = 28;
const DIM = 0.5;
const FALLOFF = [0, 0.2, 0.4, 0.6, 0.8, 1];

function maskAt(pos: number) {
  const stops: [number, number][] = [];
  for (const side of [-1, 1]) {
    for (const f of FALLOFF) stops.push([pos + side * HALF * (1 - f), DIM + (1 - DIM) * f * f * (3 - 2 * f)]);
  }
  stops.sort((a, b) => a[0] - b[0]);
  return `linear-gradient(${ANGLE}deg, ${stops.map(([at, alpha]) => `rgb(0 0 0 / ${alpha.toFixed(3)}) ${at.toFixed(1)}%`).join(", ")})`;
}

export function shiny(node: HTMLElement) {
  if (matchMedia("(prefers-reduced-motion: reduce)").matches) return;
  let raf = 0;
  let onScreen = true;
  const t0 = performance.now();
  const tick = (now: number) => {
    raf = 0;
    if (!onScreen || document.hidden) return;
    const t = Math.min(1, ((now - t0) % (SWEEP_MS + PAUSE_MS)) / SWEEP_MS);
    const eased = 0.5 - Math.cos(Math.PI * t) / 2;
    const mask = maskAt(-HALF + (100 + 2 * HALF) * eased);
    node.style.maskImage = mask;
    node.style.webkitMaskImage = mask;
    raf = requestAnimationFrame(tick);
  };
  const kick = () => {
    if (onScreen && !document.hidden && !raf) raf = requestAnimationFrame(tick);
  };
  const observer = new IntersectionObserver((entries) => {
    onScreen = entries.some((entry) => entry.isIntersecting);
    kick();
  });
  observer.observe(node);
  document.addEventListener("visibilitychange", kick);
  kick();
  return {
    destroy() {
      cancelAnimationFrame(raf);
      observer.disconnect();
      document.removeEventListener("visibilitychange", kick);
      node.style.maskImage = "";
      node.style.webkitMaskImage = "";
    },
  };
}
