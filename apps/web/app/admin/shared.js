import { Children, cloneElement, isValidElement, useCallback, useEffect, useMemo, useRef, useState } from "react";

export const time = (v) =>
  v
    ? new Intl.DateTimeFormat("id-ID", {
        dateStyle: "medium",
        timeStyle: "short",
      }).format(new Date(v))
    : "—";

export const number = (v) => new Intl.NumberFormat("id-ID").format(v || 0);

export { percent, ms, duration } from "../lib/adminFormat.js";

export async function get(url, signal) {
  const response = await fetch(url, { signal });
  if (!response.ok) {
    const failure = new Error("Tidak dapat memuat data.");
    failure.status = response.status;
    throw failure;
  }
  return response.json();
}

export function Badge({ value }) {
  return (
    <span className={`admin-badge admin-${String(value || "").toLowerCase()}`}>
      {badgeLabel[value] || value || "—"}
    </span>
  );
}

const badgeLabel = { ACTIVE: "Aktif", INACTIVE: "Nonaktif", DISABLED: "Dinonaktifkan", PENDING: "Menunggu", PENDING_SEND: "Menunggu kirim", OPEN: "Terbuka", RESOLVED: "Selesai", EXPIRED: "Kedaluwarsa", CANCELLED: "Dibatalkan", RUNNING: "Berjalan", SUCCEEDED: "Berhasil", FAILED: "Gagal", HEALTHY: "Sehat", WARN: "Peringatan", ERROR: "Galat" };

export function Metric({ label, value, note }) {
  return (
    <article className="card card--dense admin-metric">
      <span>{label}</span>
      <b>{value}</b>
      {note && <small>{note}</small>}
    </article>
  );
}

export function Empty({ children }) {
  return <p className="empty compact">{children}</p>;
}

export function useDrawerA11y(close) {
  const ref = useRef(null);
  useEffect(() => {
    ref.current?.focus();
    const onKeyDown = (event) => { if (event.key === "Escape") close(); };
    document.addEventListener("keydown", onKeyDown);
    return () => document.removeEventListener("keydown", onKeyDown);
  }, [close]);
  return ref;
}

export function Pending({ state, retry, children }) {
  if (state?.error) {
    return (
      <div className="notice error feedback" role="alert">
        <span>{state.error}</span>
        {retry && <button className="secondary" onClick={() => retry()}>Coba lagi</button>}
      </div>
    );
  }
  return <Empty>{children}</Empty>;
}

export function useLoad(url, setError, { keepPrevious = false } = {}) {
  const [result, setResult] = useState({ url: null, data: null });
  const [state, setState] = useState({ error: "", loading: true });
  const generation = useRef(0), controller = useRef(null);
  const load = useCallback(async () => {
    controller.current?.abort();
    const own = new AbortController();
    controller.current = own;
    const id = ++generation.current;
    setError("");
    setState({ error: "", loading: true });
    try {
      const data = await get(url, own.signal);
      if (id !== generation.current) return;
      setResult({ url, data });
      setState({ error: "", loading: false });
    } catch (err) {
      if (id !== generation.current || err?.name === "AbortError") return;
      setError(err.message);
      setState({ error: err.message, loading: false });
    }
  }, [url, setError]);
  useEffect(() => {
    load();
    return () => { generation.current += 1; controller.current?.abort(); };
  }, [load]);
  return [keepPrevious || result.url === url ? result.data : null, load, state];
}

export function useAdminList(path, filters, setError, { enabled = true } = {}) {
  const query = useMemo(() => new URLSearchParams(filters).toString(), [filters]);
  const scope = `${path}?${query}`;
  const [data, setData] = useState(null);
  const [state, setState] = useState({ error: "", loading: true, more: false, scope: "" });
  const generation = useRef(0), controller = useRef(null), moreFlight = useRef(false), cursor = useRef("");
  const load = useCallback(async () => {
    if (!enabled) return;
    controller.current?.abort();
    const own = new AbortController();
    controller.current = own;
    const id = ++generation.current;
    moreFlight.current = false;
    setError("");
    setState(current => ({ error: "", loading: true, more: false, scope: current.scope }));
    try {
      const next = await get(`${path}?${query}`, own.signal);
      if (id !== generation.current) return;
      cursor.current = next.nextCursor || "";
      setData(next);
      setState({ error: "", loading: false, more: false, scope });
    } catch (err) {
      if (id !== generation.current || err?.name === "AbortError") return;
      setError(err.message);
      setState(current => ({ error: err.message, loading: false, more: false, scope: current.scope }));
    }
  }, [path, query, setError, enabled, scope]);
  const more = useCallback(async () => {
    if (!enabled || !cursor.current || moreFlight.current) return;
    const id = generation.current, signal = controller.current?.signal;
    moreFlight.current = true;
    setError("");
    setState(current => ({ ...current, more: true }));
    try {
      const next = await get(`${path}?${query}&cursor=${encodeURIComponent(cursor.current)}`, signal);
      if (id !== generation.current) return;
      cursor.current = next.nextCursor || "";
      setData(current => ({ items: [...(current?.items || []), ...next.items], nextCursor: next.nextCursor }));
      setState(current => ({ ...current, more: false }));
    } catch (err) {
      if (id !== generation.current || err?.name === "AbortError") return;
      setError(err.message);
      setState(current => ({ error: err.message, loading: false, more: false, scope: current.scope }));
    } finally {
      if (id === generation.current) moreFlight.current = false;
    }
  }, [path, query, setError, scope, enabled]);
  useEffect(() => {
    if (!enabled) { generation.current += 1; controller.current?.abort(); return undefined; }
    load();
    return () => { generation.current += 1; controller.current?.abort(); };
  }, [load, enabled]);
  return [data, load, more, state];
}

export function Table({ headers, children }) {
  const rows = Children.map(children, (row) => {
    if (!isValidElement(row)) return row;
    const cells = Children.map(row.props.children, (cell, index) => {
      if (!isValidElement(cell) || cell.props.colSpan) return cell;
      return cloneElement(cell, { "data-label": headers[index] || "" });
    });
    return cloneElement(row, undefined, cells);
  });
  return (
    <div className="admin-table-wrap">
      <table className="admin-table">
        <thead>
          <tr>
            {headers.map((x) => (
              <th key={x}>{x}</th>
            ))}
          </tr>
        </thead>
        <tbody>{rows}</tbody>
      </table>
    </div>
  );
}
