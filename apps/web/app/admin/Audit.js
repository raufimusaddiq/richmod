import { useEffect, useRef, useState } from "react";
import { time, Empty, Pending, useAdminList, get, Table } from "./shared";

export default function Audit({ setError }) {
  const [kind, setKind] = useState("all"), [filters, setFilters] = useState({ action: "", range: "24h" });
  const platform = kind === "platform";
  const household = kind === "household";
  const [query, setQuery] = useState(""), [selected, setSelected] = useState(null), [options, setOptions] = useState(null), [optionsFor, setOptionsFor] = useState(""), [picking, setPicking] = useState(false), [pickError, setPickError] = useState("");
  const pickerSeq = useRef(0);
  const path = platform ? "/api/v1/admin/audit/platform" : household ? "/api/v1/admin/audit/household" : "/api/v1/admin/audit/all";
  const auditFilters = household && selected ? { ...filters, householdId: selected.id } : filters;
  const enabled = !household || Boolean(selected);
  const [data, refresh, more, state] = useAdminList(path, auditFilters, household ? NOOP_SET_ERROR : setError, { enabled });
  const scope = `${path}?${new URLSearchParams(auditFilters).toString()}`;
  const ready = enabled && data && state.scope === scope;

  useEffect(() => {
    if (!household || selected) { setOptions(null); setOptionsFor(""); setPicking(false); setPickError(""); return undefined; }
    const needle = query.trim();
    if (needle.length < 2) { setOptions(null); setOptionsFor(""); setPicking(false); setPickError(""); return undefined; }
    const seq = ++pickerSeq.current;
    const controller = new AbortController();
    setOptions(null); setOptionsFor(""); setPickError(""); setPicking(true);
    get(`/api/v1/admin/households?q=${encodeURIComponent(needle)}`, controller.signal)
      .then((rows) => { if (pickerSeq.current === seq) { setOptions(Array.isArray(rows) ? rows.slice(0, 10) : []); setOptionsFor(needle); } })
      .catch((err) => { if (pickerSeq.current === seq && err?.name !== "AbortError") { setOptions(null); setOptionsFor(""); setPickError("Pencarian keluarga gagal. Coba lagi."); } })
      .finally(() => { if (pickerSeq.current === seq) setPicking(false); });
    return () => controller.abort();
  }, [household, selected, query]);

  function onQuery(value) {
    pickerSeq.current += 1;
    setQuery(value);
    setOptions(null); setOptionsFor(""); setPickError(""); setPicking(false);
    if (selected) setSelected(null);
  }
  function choose(item) {
    pickerSeq.current += 1;
    setSelected(item);
    setQuery(item.name);
    setOptions(null); setOptionsFor(""); setPickError("");
  }
  function changeKind(next) {
    pickerSeq.current += 1;
    setKind(next);
    setQuery(""); setSelected(null); setOptions(null); setOptionsFor(""); setPickError("");
  }

  if (!household && !data) return <Pending state={state} retry={refresh}>Memuat audit…</Pending>;
  return (
    <section className="admin-stack">
      <div className="admin-section-head">
        <div>
          <span className="eyebrow">Kejadian audit permanen</span>
          <h2>Audit</h2>
        </div>
        <button className="secondary" onClick={refresh} disabled={!enabled}>Perbarui</button>
      </div>
      <div className="admin-filters">
        <select aria-label="Jenis audit" value={kind} onChange={(e) => changeKind(e.target.value)}><option value="all">Semua</option><option value="platform">Platform</option><option value="household">Keluarga</option></select>
        {household && <div>
          <input aria-label="Cari keluarga" placeholder="Nama keluarga atau email pemilik" value={query} onChange={(e) => onQuery(e.target.value)} />
          {!selected && query.trim().length >= 2 && <div>
            {picking && <p className="empty compact" role="status">Mencari keluarga…</p>}
            {pickError && <p className="empty compact" role="alert">{pickError}</p>}
            {!picking && !pickError && optionsFor === query.trim() && options?.length === 0 && <p className="empty compact" role="status">Tidak ada keluarga yang cocok.</p>}
            {optionsFor === query.trim() && options?.map((item) => <button key={item.id} type="button" className="secondary" onClick={() => choose(item)}>{item.name}</button>)}
          </div>}
          {selected && <p className="empty compact" role="status">Menampilkan audit {selected.name}. Ubah pencarian untuk memilih keluarga lain.</p>}
        </div>}
        <input aria-label="Tindakan audit" placeholder="Tindakan" value={filters.action} onChange={(e) => setFilters({...filters, action:e.target.value})} />
        <select aria-label="Rentang audit" value={filters.range} onChange={(e) => setFilters({...filters, range:e.target.value})}><option value="1h">1 jam</option><option value="24h">24 jam</option><option value="7d">7 hari</option><option value="30d">30 hari</option></select>
      </div>
      {household && !selected ? <Empty>Pilih keluarga dari hasil pencarian untuk melihat auditnya.</Empty> : !ready ? <Pending state={state} retry={refresh}>Memuat audit…</Pending> : <>{state.error && <Pending state={state} retry={refresh}>Memuat audit…</Pending>}<Table headers={["Waktu", "Aksi", "Pelaku", "Jenis objek", "Ringkasan"]}>
        {data.items.length ? (
          data.items.map((x) => (
            <tr key={x.id}>
              <td>{time(x.createdAt)}</td>
              <td>{x.action}</td>
              <td>{x.actorEmail || "—"}</td>
              <td>{x.entityType}</td>
              <td>
                <AuditSummary item={x} />
              </td>
            </tr>
          ))
        ) : (
          <tr>
            <td colSpan="5">
              <Empty>Belum ada audit pada rentang ini.</Empty>
            </td>
          </tr>
        )}
      </Table>{data.nextCursor && <button className="secondary admin-more" disabled={state.more} onClick={more}>Muat berikutnya</button>}</>}
    </section>
  );
}

const NOOP_SET_ERROR = () => {};

function AuditSummary() {
  return <span>Perubahan administratif tercatat.</span>;
}
