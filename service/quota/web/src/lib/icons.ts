import { paths } from "./hugeicons";

export type IconName = keyof typeof paths;

/**
 * An icon from HugeIcons' Stroke Rounded set as SVG markup, for {@html}.
 * size is its side in pixels; stroke the drawn line width in pixels,
 * whatever the size. It takes the text color and is hidden from screen
 * readers: a button that needs a name has its own aria-label.
 */
export function ico(name: IconName, size = 16, stroke = 1.5, cls = "") {
  return `<svg class="ico${cls ? " " + cls : ""}" aria-hidden="true" focusable="false" width="${size}" height="${size}" viewBox="0 0 24 24" fill="none" stroke-width="${+((stroke * 24) / size).toFixed(3)}">${paths[name]}</svg>`;
}

export const XIcon = ico("close", 14, 1.6);
export const InfoIcon = ico("info", 14, 1.5);
