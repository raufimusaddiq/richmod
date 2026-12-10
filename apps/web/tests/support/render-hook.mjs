import { createRequire } from "node:module";

const require = createRequire(import.meta.url);
const React = require("react");
const internals = React.__CLIENT_INTERNALS_DO_NOT_USE_OR_WARN_USERS_THEY_CANNOT_UPGRADE;

export function renderHook(callback) {
  const slots = [], effects = [];
  let index = 0, result, rendering = false, dirty = false;
  const same = (a, b) => a && b && a.length === b.length && a.every((value, position) => Object.is(value, b[position]));
  const dispatcher = {
    useState(initial) {
      const i = index++;
      if (!slots[i]) slots[i] = { value: typeof initial === "function" ? initial() : initial };
      const slot = slots[i];
      return [slot.value, next => { const value = typeof next === "function" ? next(slot.value) : next; if (!Object.is(value, slot.value)) { slot.value = value; render(); } }];
    },
    useRef(initial) { const i = index++; if (!slots[i]) slots[i] = { current: initial }; return slots[i]; },
    useCallback(fn, deps) { const i = index++; if (!slots[i] || !same(slots[i].deps, deps)) slots[i] = { deps, fn }; return slots[i].fn; },
    useMemo(fn, deps) { const i = index++; if (!slots[i] || !same(slots[i].deps, deps)) slots[i] = { deps, value: fn() }; return slots[i].value; },
    useEffect(fn, deps) { const i = index++; if (!effects[i] || !same(effects[i].deps, deps)) { effects[i] = { ...effects[i], pending: fn, deps }; } },
  };
  function render() {
    if (rendering) { dirty = true; return; }
    rendering = true;
    do {
      dirty = false; index = 0;
      const previous = internals.H; internals.H = dispatcher;
      try { result = callback(); } finally { internals.H = previous; }
      for (const effect of effects) if (effect?.pending) { effect.cleanup?.(); const run = effect.pending; effect.pending = null; effect.cleanup = run(); }
    } while (dirty);
    rendering = false;
  }
  render();
  return { get current() { return result; }, unmount() { for (const effect of effects) effect?.cleanup?.(); } };
}

export const deferred = () => { let resolve, reject; const promise = new Promise((a, b) => { resolve = a; reject = b; }); return { promise, resolve, reject }; };
export const tick = () => new Promise(resolve => setImmediate(resolve));
