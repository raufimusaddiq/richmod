import InteractionWeekly from "./InteractionWeekly";
import { eventLabel, laneLabel, taskLabel } from "./labels";
import { time, number, percent, duration, Badge, Metric, Empty, Pending, useLoad, Table } from "./shared";

export default function Overview({ setError }) {
  const [data, refresh, state] = useLoad("/api/v1/admin/overview", setError);
  const [reviewHealth] = useLoad(
    "/api/v1/admin/reviews/summary?range=24h",
    setError,
  );
  if (!data) return <Pending state={state} retry={refresh}>Memuat ringkasan…</Pending>;
  return (
    <section className="admin-stack">
      <div className="admin-section-head">
        <div>
          <span className="eyebrow">Status layanan</span>
          <h2>Ringkasan</h2>
        </div>
        <button className="secondary" onClick={refresh}>
          Perbarui
        </button>
      </div>
      <div className="admin-metrics" data-stagger=".admin-metric">
        <Metric
          label="Layanan"
          value={<Badge value={data.status} />}
          note={`Dicek ${time(data.checkedAt)}`}
        />
        <Metric
          label="Antrean"
          value={`${number(data.jobs.pending)} menunggu`}
          note={`${number(data.jobs.running)} berjalan`}
        />
        <Metric
          label="Gagal 24 jam"
          value={number(data.jobs.failed24h)}
          note="Tugas selesai atau gagal"
        />
        <Metric label="Tinjauan terbuka" value={number(data.reviews.open)} />
      </div>
      <details className="admin-summary-details">
        <summary>Rincian kesehatan layanan</summary>
        <div className="admin-metrics admin-metrics-secondary">
          <Metric label="Keluarga" value={number(data.households.total)} />
          <Metric
            label="Pemroses latar"
            value={<Badge value={data.worker.healthy ? "HEALTHY" : "WARN"} />}
            note={
              data.worker.lastHeartbeatAt
                ? `Terlihat ${time(data.worker.lastHeartbeatAt)}`
                : "Belum ada sinyal kesehatan"
            }
          />
          <Metric
            label="Model AI 24 jam"
            value={number(data.llm.calls24h)}
            note={`${number(data.llm.failed24h)} gagal`}
          />
          <Metric
            label="Keberhasilan model AI"
            value={
              data.llm.successRate == null
                ? "—"
                : percent(data.llm.successRate)
            }
            note="24 jam"
          />
          <Metric
            label="Cakupan review Telegram"
            value={percent(reviewHealth?.telegramActionableCoverageRate)}
            note="24 jam"
          />
          <Metric
            label="Dialihkan ke web"
            value={percent(reviewHealth?.webEscapeRate)}
            note="24 jam"
          />
          <Metric
            label="Kirim review gagal"
            value={number(reviewHealth?.deliveryFailed)}
            note="24 jam"
          />
        </div>
      </details>
      <div className="admin-grid">
        <article className="surface admin-panel">
          <div className="section-title">
            <h2>Antrean per jalur</h2>
          </div>
          {data.jobs.lanes.map((l) => (
            <div className="admin-lane" key={l.lane}>
              <b>{laneLabel(l.lane)}</b>
              <span>
                {l.pending} menunggu · {l.running} berjalan
              </span>
              <small>
                {l.oldestDueAgeMs == null
                  ? "Tidak ada tugas jatuh tempo"
                  : `Tertua ${duration(l.oldestDueAgeMs)}`}
              </small>
            </div>
          ))}
        </article>
        <article className="surface admin-panel">
          <div className="section-title">
            <h2>Model AI 24 jam</h2>
          </div>
          <dl className="admin-definition">
            <dt>Tingkat keberhasilan</dt>
            <dd>
              {data.llm.successRate == null
                ? "—"
                : percent(data.llm.successRate)}
            </dd>
            <dt>P95</dt>
            <dd>
              {data.llm.p95DurationMs == null
                ? "—"
                : `${Math.round(data.llm.p95DurationMs)} ms`}
            </dd>
            <dt>Token</dt>
            <dd>
              {number(
                (data.llm.inputTokens || 0) + (data.llm.outputTokens || 0),
              )}
            </dd>
            <dt>Model AI</dt>
            <dd>
              {data.integrations.llmGatewayConfigured
                ? "Terkonfigurasi"
                : "Tidak dikonfigurasi"}
            </dd>
          </dl>
        </article>
      </div>
      <InteractionWeekly />
      <article className="surface admin-panel">
        <div className="section-title"><h2>Kejadian terbaru</h2></div>
        {data.recentEvents?.length ? <Table headers={["Waktu", "Keparahan", "Kejadian", "Bagian", "Rincian"]}>{data.recentEvents.map((x, i) => <tr key={`${x.referenceId}-${i}`}><td>{time(x.createdAt)}</td><td><Badge value={x.severity} /></td><td>{eventLabel(x.type)}</td><td>{taskLabel(x.component)}</td><td>{x.errorClass ? `Galat: ${x.errorClass}` : "Tercatat"}</td></tr>)}</Table> : <Empty>Belum ada kejadian.</Empty>}
      </article>
    </section>
  );
}
