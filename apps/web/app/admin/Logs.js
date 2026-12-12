import { useState } from "react";
import { time, Badge, Empty, Pending, useAdminList, Table } from "./shared";

const eventLabels = { JOB_RETRY: "Tugas diulang", JOB_FAILED: "Tugas gagal", LLM_FAILED: "Model AI gagal", SOURCE_FAILED: "Sumber gagal" };
const eventLabel = (type) => eventLabels[type] || "Kejadian tercatat";

export default function Logs({ setError }) {
  const [filters, setFilters] = useState({ type: "", severity: "", component: "", range: "24h", q: "" });
  const [data, refresh, more, state] = useAdminList("/api/v1/admin/logs", filters, setError);
  if (!data) return <Pending state={state} retry={refresh}>Memuat log…</Pending>;
  return (
    <section className="admin-stack">
      <div className="admin-section-head">
        <div>
          <span className="eyebrow">Kejadian terstruktur</span>
          <h2>Log</h2>
        </div>
        <button className="secondary" onClick={refresh}>
          Perbarui
        </button>
      </div>
      <div className="admin-filters">
        <select aria-label="Jenis kejadian" value={filters.type} onChange={(e) => setFilters({...filters, type:e.target.value})}><option value="">Semua kejadian</option><option value="JOB_RETRY">Tugas diulang</option><option value="JOB_FAILED">Tugas gagal</option><option value="LLM_FAILED">Model AI gagal</option><option value="SOURCE_FAILED">Sumber gagal</option></select>
        <select aria-label="Keparahan" value={filters.severity} onChange={(e) => setFilters({...filters, severity:e.target.value})}><option value="">Semua tingkat keparahan</option><option value="WARN">Peringatan</option><option value="ERROR">Galat</option></select>
        <input aria-label="Komponen" placeholder="Komponen" value={filters.component} onChange={(e) => setFilters({...filters, component:e.target.value})} />
        <select aria-label="Rentang log" value={filters.range} onChange={(e) => setFilters({...filters, range:e.target.value})}><option value="1h">1 jam</option><option value="24h">24 jam</option><option value="7d">7 hari</option><option value="30d">30 hari</option></select>
        <input aria-label="Cari berdasarkan ID referensi" type="search" enterKeyHint="search" placeholder="Cari berdasarkan ID referensi" value={filters.q} onChange={(e) => setFilters({...filters, q:e.target.value})} />
      </div>
      <Table
        headers={[
          "Waktu",
          "Keparahan",
          "Kejadian",
          "Bagian",
          "Keterangan",
        ]}
      >
        {data.items.length ? (
          data.items.map((x, i) => (
            <tr key={`${x.referenceId}-${i}`}>
              <td>{time(x.createdAt)}</td>
              <td>
                <Badge value={x.severity} />
              </td>
              <td>{eventLabel(x.type)}</td>
              <td>{x.component}</td>
              <td>{x.errorClass ? `Galat: ${x.errorClass}` : "Tercatat"}</td>
            </tr>
          ))
        ) : (
          <tr>
            <td colSpan="5">
              <Empty>Belum ada kejadian.</Empty>
            </td>
          </tr>
        )}
      </Table>
      {data.nextCursor && <button className="secondary admin-more" disabled={state.more} onClick={more}>Muat berikutnya</button>}
    </section>
  );
}
