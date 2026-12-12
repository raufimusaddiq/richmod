import { useState } from "react";
import Presence from "../components/Presence";
import { time, duration, ms, Badge, Empty, Pending, useDrawerA11y, useLoad, useAdminList, Table } from "./shared";
import { traceSuffix } from "./trace";
import { laneLabel, taskLabel } from "./labels";

const referenceLabels = {
  source_event_id: "Peristiwa sumber",
  document_id: "Dokumen",
  insight_id: "Pembahasan AI",
  review_item_id: "Tinjauan",
};

export default function Jobs({ setError }) {
  const [filters, setFilters] = useState({ status: "", lane: "", type: "", range: "24h", q: "" });
  const [data, refresh, more, state] = useAdminList("/api/v1/admin/jobs", filters, setError), [selected, setSelected] = useState(null);
  if (!data) return <Pending state={state} retry={refresh}>Memuat tugas…</Pending>;
  return (
    <section className="admin-stack">
      <div className="admin-section-head">
        <div>
          <span className="eyebrow">Antrean tugas</span>
          <h2>Tugas</h2>
        </div>
        <button className="secondary" onClick={refresh}>
          Perbarui
        </button>
      </div>
      <div className="admin-filters">
        <select aria-label="Status tugas" value={filters.status} onChange={(e) => setFilters({...filters, status:e.target.value})}><option value="">Semua status</option><option value="FAILED">Gagal</option><option value="PENDING">Menunggu</option><option value="RUNNING">Berjalan</option><option value="SUCCEEDED">Berhasil</option></select>
        <select aria-label="Jalur tugas" value={filters.lane} onChange={(e) => setFilters({...filters, lane:e.target.value})}><option value="">Semua jalur</option><option value="INTERACTIVE">Interaktif</option><option value="DETERMINISTIC">Deterministik</option><option value="DEFAULT">Bawaan</option><option value="BACKGROUND">Latar belakang</option></select>
        <input aria-label="Jenis tugas" placeholder="Jenis tugas" value={filters.type} onChange={(e) => setFilters({...filters, type:e.target.value})} />
        <select aria-label="Rentang tugas" value={filters.range} onChange={(e) => setFilters({...filters, range:e.target.value})}><option value="1h">1 jam</option><option value="24h">24 jam</option><option value="7d">7 hari</option><option value="30d">30 hari</option></select>
        <input aria-label="Cari ID tugas" type="search" enterKeyHint="search" placeholder="Cari ID tugas" value={filters.q} onChange={(e) => setFilters({...filters, q:e.target.value})} />
      </div>
      <Table
        headers={[
          "Status",
          "Jenis",
          "Jalur",
          "Percobaan",
          "Durasi",
          "Diperbarui",
          "Detail",
        ]}
      >
        {data.items.length ? (
          data.items.map((item) => (
            <tr key={item.id}>
              <td>
                <Badge value={item.status} />
              </td>
              <td>{taskLabel(item.type)}</td>
              <td>{laneLabel(item.lane)}</td>
              <td>
                {item.attempts}/{item.maxAttempts}
              </td>
              <td>
                {item.startedAt && item.finishedAt
                  ? duration(new Date(item.finishedAt) - new Date(item.startedAt))
                  : "—"}
              </td>
              <td>{time(item.updatedAt)}</td>
              <td><button className="admin-link" aria-label={`Detail tugas ${taskLabel(item.type)} ${traceSuffix(item.id)}`} onClick={() => setSelected(item.id)}>Lihat detail</button></td>
            </tr>
          ))
        ) : (
          <tr>
            <td colSpan="7">
              <Empty>Tidak ada tugas pada rentang ini.</Empty>
            </td>
          </tr>
        )}
      </Table>
      {data.nextCursor && <button className="secondary admin-more" disabled={state.more} onClick={more}>Muat berikutnya</button>}
      <Presence show={Boolean(selected)}>{() => (
        <JobDetail
          key={selected}
          id={selected}
          close={() => setSelected(null)}
          setError={setError}
        />
      )}</Presence>
    </section>
  );
}

function JobDetail({ id, close, setError }) {
  const [data, reload, state] = useLoad(`/api/v1/admin/jobs/${id}`, setError);
  const drawer = useDrawerA11y(close);
  const references = Object.entries(referenceLabels)
    .filter(([kind]) => Object.hasOwn(data?.references || {}, kind) && data.references[kind])
    .map(([kind, label]) => ({ kind, label, suffix: traceSuffix(data.references[kind]) }));
  return (
    <aside
      ref={drawer}
      tabIndex={-1}
      className="admin-drawer"
      role="dialog"
      aria-modal="true"
      aria-label="Detail tugas"
    >
      <button className="secondary" onClick={close}>
        Tutup
      </button>
      {!data ? (
        <Pending state={state} retry={reload}>Memuat…</Pending>
      ) : (
        <>
          <h2>Tugas</h2>
          <dl className="admin-definition">
            <dt>Jenis</dt>
            <dd>{taskLabel(data.type)}</dd>
            <dt>Jalur</dt>
            <dd>{laneLabel(data.lane)}</dd>
            <dt>Status</dt>
            <dd>
              <Badge value={data.status} />
            </dd>
            <dt>Percobaan</dt>
            <dd>
              {data.attempts}/{data.maxAttempts}
            </dd>
            <dt>Dibuat</dt>
            <dd>{time(data.createdAt)}</dd>
            <dt>Mulai</dt>
            <dd>{time(data.startedAt)}</dd>
            <dt>Selesai</dt>
            <dd>{time(data.finishedAt)}</dd>
          </dl>
          <h3>Referensi terkait</h3>
          {references.length ? (
            <dl className="admin-definition">
              {references.map(({ kind, label, suffix }) => (
                <div key={kind} style={{ display: "contents" }}>
                  <dt>{label}</dt>
                  <dd>Kode telusur {suffix}</dd>
                </div>
              ))}
            </dl>
          ) : (
            <Empty>Tidak ada referensi terkait.</Empty>
          )}
          <h3>Riwayat percobaan ulang</h3>
          {data.retries.length ? (
            <Table headers={["#", "Galat", "Durasi", "Waktu"]}>
              {data.retries.map((x) => (
                <tr key={x.attempt}>
                  <td>{x.attempt}</td>
                  <td>{x.errorClass}</td>
                  <td>{ms(x.durationMs)}</td>
                  <td>{time(x.failedAt)}</td>
                </tr>
              ))}
            </Table>
          ) : (
            <Empty>Belum ada percobaan ulang.</Empty>
          )}
        </>
      )}
    </aside>
  );
}
