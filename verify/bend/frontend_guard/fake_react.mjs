let active = null;
let slot = 0;

export function mount(component) {
  const node = { cells: [], effects: [], cleanups: [], live: true, dirty: false };
  const render = () => {
    const previous = active;
    active = node;
    slot = 0;
    component();
    active = previous;
    node.dirty = false;
  };
  render();
  return {
    flush() {
      if (node.dirty) render();
    },
    unmount() {
      node.live = false;
      for (const cleanup of node.cleanups) if (typeof cleanup === "function") cleanup();
    },
  };
}

export function useState(initial) {
  const node = active, index = slot++;
  if (!(index in node.cells)) node.cells[index] = typeof initial === "function" ? initial() : initial;
  const set = value => {
    if (!node.live) return;
    node.cells[index] = typeof value === "function" ? value(node.cells[index]) : value;
    node.dirty = true;
  };
  return [node.cells[index], set];
}

export function useRef(initial) {
  const node = active, index = slot++;
  if (!(index in node.cells)) node.cells[index] = { current: initial };
  return node.cells[index];
}

export function useCallback(fn) {
  return fn;
}

export function useEffect(fn) {
  const node = active, index = slot++;
  if (index in node.effects) return;
  node.effects[index] = true;
  node.cleanups[index] = fn();
}
