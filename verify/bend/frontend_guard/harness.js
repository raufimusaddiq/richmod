import { mount, useState } from "react";
import { useBusyMap, useDrawerRecord, useGuardedLoad } from "../../../apps/web/app/lib/useLoadState.js";

export function loadDriver(fetchValue) {
  const state = { api: null, data: null };
  function Probe() {
    const [data, setData] = useState(null);
    const loader = useGuardedLoad(async ({ signal, current }) => {
      const value = await fetchValue(signal);
      if (current()) setData(value);
      return value;
    });
    state.api = loader;
    state.data = data;
  }
  const tree = mount(Probe);
  return {
    run: () => state.api.run(),
    flush: () => tree.flush(),
    unmount: () => tree.unmount(),
    snapshot: () => `${state.api.status}:${state.data ?? "-"}`,
  };
}

export function drawerDriver(fetchValue) {
  const state = { api: null };
  function Probe() {
    state.api = useDrawerRecord((id, signal) => fetchValue(id, signal));
  }
  const tree = mount(Probe);
  return {
    open: (id, seed) => state.api.open(id, seed),
    close: () => state.api.close(),
    retry: () => state.api.retry(),
    flush: () => tree.flush(),
    unmount: () => tree.unmount(),
    snapshot: () => `${state.api.status}:${state.api.data ?? "-"}:${state.api.id ?? "-"}`,
  };
}

export function busyDriver() {
  const state = { api: null };
  function Probe() {
    state.api = useBusyMap();
  }
  const tree = mount(Probe);
  return {
    begin: task => state.api.run("k", task),
    flush: () => tree.flush(),
    unmount: () => tree.unmount(),
    snapshot: () => (state.api.busy.k ? "held" : "free"),
  };
}
