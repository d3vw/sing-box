<script lang="ts" generics="V extends string">
  // A segmented switch; the indicator slides under the option picked. One
  // tab stop, worked like radio buttons: the arrow keys pick the next option.
  interface Props {
    options: { v: V; label: string }[];
    value: V;
    label?: string;
    id?: string;
    onpick: (v: V, button: HTMLButtonElement) => void;
  }
  let { options, value, label, id, onpick }: Props = $props();
  const index = $derived(Math.max(0, options.findIndex((o) => o.v === value)));
  let box = $state<HTMLElement>();

  function key(e: KeyboardEvent) {
    const step = ({ ArrowLeft: -1, ArrowUp: -1, ArrowRight: 1, ArrowDown: 1 } as Record<string, number>)[e.key];
    if (!step) return;
    e.preventDefault();
    const to = (index + step + options.length) % options.length;
    const button = box!.querySelectorAll("button")[to];
    button.focus();
    onpick(options[to].v, button);
  }
</script>

<div class="seg" role="radiogroup" aria-label={label} {id} tabindex="-1" bind:this={box} onkeydown={key}>
  <i aria-hidden="true" style:transform="translateX({index * 100}%)"></i>
  {#each options as o, i (o.v)}
    <button type="button" role="radio" aria-checked={i === index} tabindex={i === index ? 0 : -1} onclick={(e) => onpick(o.v, e.currentTarget)}>{o.label}</button>
  {/each}
</div>
