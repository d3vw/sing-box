// A confirm box in the page's own style, in place of the browser's.

export interface Ask {
  title: string;
  /** The confirming button's label. */
  ok: string;
  /** Red for actions that remove or throw something away. */
  danger?: boolean;
  resolve: (yes: boolean) => void;
}

export const asking = $state<{ q: Ask | null }>({ q: null });

export function ask(o: Omit<Ask, "resolve">): Promise<boolean> {
  asking.q?.resolve(false);
  return new Promise((resolve) => (asking.q = { ...o, resolve }));
}
