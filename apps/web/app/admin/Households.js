import { useEffect, useState } from "react";
import { entityLabel, taskLabel } from "./labels";
import { auditActionText } from "../lib/labels";
import Presence from "../components/Presence";
import useDialogs from "../components/useDialogs";
import { time, Badge, Empty, Pending, useDrawerA11y, useLoad, Table } from "./shared";

const provisionErrors = {
  USER_ALREADY_EXISTS: "Email ini sudah dipakai pengguna lain. Keluarga baru butuh email pemilik baru.",
  TELEGRAM_ID_ALREADY_LINKED: "Akun Telegram ini sudah terikat ke pengguna lain (termasuk anggota yang sudah dihapus) dan tidak bisa dipakai ulang.",
  INVALID_HOUSEHOLD_REQUEST: "Periksa nama keluarga, nama pemilik, email, dan ID Telegram.",
  OWNER_ALREADY_ENROLLED: "Pemilik sudah mengaktifkan akunnya; undangan baru tidak diperlukan.",
  HOUSEHOLD_OWNER_NOT_FOUND: "Pemilik aktif keluarga ini tidak ditemukan.",
  HOUSEHOLD_CREATE_FAILED: "Keluarga belum dapat dibuat. Tidak ada yang tersimpan; coba lagi.",
  OWNER_INVITE_FAILED: "Undangan pemilik belum dapat dibuat. Coba lagi.",
  ADMIN_AUDIT_FAILED: "Audit platform gagal dicatat, jadi perubahan dibatalkan. Coba lagi.",
  SUPER_ADMIN_REQUIRED: "Hanya Super Admin yang dapat membuat keluarga.",
};

export async function postProvision(url, payload) {
  const response = await fetch(url, {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: payload ? JSON.stringify(payload) : undefined,
  });
  const body = await response.json().catch(() => ({}));
  if (!response.ok) throw new Error(provisionErrors[body.error] || "Permintaan ditolak server.");
  return body;
}

function InviteLink({ invite, title, onDismiss }) {
  const link = typeof window === "undefined" ? invite.link : window.location.origin + invite.link;
  const [copied, setCopied] = useState("");
  useEffect(() => { setCopied(""); }, [link]);
  async function copy() {
    try {
      if (!navigator.clipboard) throw new Error("clipboard unavailable");
      await navigator.clipboard.writeText(link);
      setCopied("Tautan tersalin.");
    } catch {
      setCopied("Tidak bisa menyalin otomatis. Pilih tautan di kolom lalu salin manual.");
    }
  }
  return (
    <section className="panel" aria-live="polite">
      <div>
        <span className="eyebrow">Undangan pemilik</span>
        <h2>{title}</h2>
        <p>Kirim tautan ini langsung kepada pemilik. Sekali pakai, berlaku sampai {time(invite.expiresAt)}, dan hanya ditampilkan sekarang.</p>
      </div>
      <div className="invite-actions">
        <input aria-label="Tautan undangan pemilik" readOnly value={link} onFocus={(event) => event.target.select()} />
        <button className="secondary" onClick={copy}>Salin tautan</button>
        {onDismiss && <button className="secondary" onClick={onDismiss}>Sembunyikan</button>}
      </div>
      {copied && <p className="notice" role="status">{copied}</p>}
    </section>
  );
}

function CreateHousehold({ onCreated, setError }) {
  const [busy, setBusy] = useState(false);
  async function submit(event) {
    event.preventDefault();
    const form = new FormData(event.currentTarget);
    const telegram = String(form.get("telegramUserId") || "").trim();
    if (telegram && !/^[1-9][0-9]{0,17}$/.test(telegram)) {
      setError("ID Telegram harus berupa angka.");
      return;
    }
    setBusy(true);
    try {
      const created = await postProvision("/api/v1/admin/households", {
        householdName: form.get("householdName"),
        ownerName: form.get("ownerName"),
        ownerEmail: form.get("ownerEmail"),
        ...(telegram ? { telegramUserId: Number(telegram) } : {}),
      });
      event.target.reset();
      onCreated(created);
    } catch (err) {
      setError(err.message);
    } finally {
      setBusy(false);
    }
  }
  return (
    <section className="family-section">
      <div className="panel-title">
        <h2>Buat keluarga baru</h2>
        <span>Pemilik diundang lewat tautan</span>
      </div>
      <form className="member-form" onSubmit={submit}>
        <input aria-label="Nama keluarga" name="householdName" autoCapitalize="words" enterKeyHint="next" placeholder="Nama keluarga" maxLength="120" required />
        <input aria-label="Nama pemilik" name="ownerName" autoCapitalize="words" enterKeyHint="next" placeholder="Nama pemilik" maxLength="120" required />
        <input aria-label="Email pemilik" name="ownerEmail" type="email" enterKeyHint="next" placeholder="Email pemilik" maxLength="254" required />
        <input aria-label="ID Telegram pemilik (opsional)" name="telegramUserId" inputMode="numeric" enterKeyHint="done" placeholder="ID Telegram (opsional)" />
        <button disabled={busy}>{busy ? "Membuat…" : "Buat keluarga"}</button>
      </form>
    </section>
  );
}

export default function Households({ setError }) {
  const [data, refresh, state] = useLoad("/api/v1/admin/households", setError),
    [selected, setSelected] = useState(null),
    [creating, setCreating] = useState(false),
    [created, setCreated] = useState(null);
  if (!data) return <Pending state={state} retry={refresh}>Memuat keluarga…</Pending>;
  return (
    <section className="admin-stack">
      <div className="admin-section-head">
        <div>
          <h2>Keluarga</h2>
        </div>
        <div className="admin-actions">
          <button onClick={() => setCreating((open) => !open)} aria-expanded={creating}>
            {creating ? "Tutup formulir" : "Buat keluarga"}
          </button>
          <button className="secondary" onClick={refresh}>
            Perbarui
          </button>
        </div>
      </div>
      {creating && (
        <CreateHousehold
          setError={setError}
          onCreated={(result) => {
            setCreated(result);
            setCreating(false);
            refresh();
          }}
        />
      )}
      {created && <InviteLink key={created.invite.link} onDismiss={() => setCreated(null)} invite={created.invite} title={`${created.household.name} dibuat untuk ${created.owner.email}`} />}
      <Table
        headers={[
          "Keluarga",
          "Anggota",
          "Transaksi",
          "Tinjauan",
          "Aktivitas terakhir",
          "Dibuat",
        ]}
      >
        {data.map((x) => (
          <tr key={x.id}>
            <td>
              <button className="admin-link" aria-label={`Detail keluarga ${x.name}`} onClick={() => setSelected(x.id)}><b>{x.name}</b></button>
            </td>
            <td>{x.members}</td>
            <td>{x.transactions}</td>
            <td>{x.openReviews}</td>
            <td>{time(x.lastActivityAt)}</td>
            <td>{time(x.createdAt)}</td>
          </tr>
        ))}
      </Table>
      <Presence show={Boolean(selected)}>{() => (
        <HouseholdDetail
          key={selected}
          id={selected}
          close={() => setSelected(null)}
          setError={setError}
        />
      )}</Presence>
    </section>
  );
}

function HouseholdDetail({ id, close, setError }) {
  const [data, reload, state] = useLoad(`/api/v1/admin/households/${id}/overview`, setError);
  const { confirm, dialogs } = useDialogs();
  const [ownerInvite, setOwnerInvite] = useState(null);
  const [reissuing, setReissuing] = useState(false);
  const drawer = useDrawerA11y(close);
  const pendingOwner = data?.memberItems?.find((x) => x.role === "OWNER" && x.active && !x.enrolled);
  const enrolledOwner = data?.memberItems?.find((x) => x.role === "OWNER" && x.active && x.enrolled);
  useEffect(() => {
    if (!data || !ownerInvite) return;
    if (ownerInvite.kind === "invite" && !pendingOwner) setOwnerInvite(null);
    if (ownerInvite.kind === "reset" && !enrolledOwner) setOwnerInvite(null);
  }, [data, ownerInvite, pendingOwner, enrolledOwner]);
  async function reissue() {
    if (reissuing) return;
    setReissuing(true);
    try {
      const issued = await postProvision(`/api/v1/admin/households/${id}/owner-invite`);
      setOwnerInvite({ ...issued, kind: "invite" });
      reload();
    } catch (err) {
      setError(err.message);
    } finally {
      setReissuing(false);
    }
  }
  async function resetOwnerPassword() {
    if (reissuing) return;
    if (!(await confirm(`Buat tautan atur ulang kata sandi untuk ${enrolledOwner.email}? Kata sandi lama berlaku sampai tautan dipakai.`, { confirmLabel: "Buat tautan" }))) return;
    setReissuing(true);
    try {
      const issued = await postProvision(`/api/v1/admin/households/${id}/owner-invite`, { reset: true });
      setOwnerInvite({ ...issued, kind: "reset" });
      reload();
    } catch (err) {
      setError(err.message);
    } finally {
      setReissuing(false);
    }
  }
  return (
    <aside
      ref={drawer}
      tabIndex={-1}
      className="admin-drawer"
      role="dialog"
      aria-modal="true"
      aria-label="Detail keluarga"
    >
      {dialogs}
      <button className="secondary" onClick={close}>
        Tutup
      </button>
      {!data ? (
        <Pending state={state} retry={reload}>Memuat…</Pending>
      ) : (
        <>
          <h2>{data.name}</h2>
          <dl className="admin-definition">
            <dt>Zona waktu</dt>
            <dd>{data.timezone}</dd>
            <dt>Anggota</dt>
            <dd>{data.members}</dd>
            <dt>Transaksi</dt>
            <dd>{data.transactions}</dd>
            <dt>Tinjauan terbuka</dt>
            <dd>{data.openReviews}</dd>
            <dt>Notifikasi bank aktif</dt>
            <dd>{data.integrations.activeBankListeners}</dd>
            <dt>Telegram terhubung</dt>
            <dd>{data.integrations.telegramLinked}</dd>
            <dt>Sumber gaji utama</dt>
            <dd>
              {data.integrations.primarySalaryConfigured ? "Ya" : "Tidak"}
            </dd>
          </dl>
          {data.reviewDiagnostics && (
            <details className="admin-disclosure">
              <summary>Detail tinjauan</summary>
              <dl className="admin-definition">
                <dt>Bisa ditinjau di Telegram</dt>
                <dd>{data.reviewDiagnostics.eligibleTelegram}</dd>
                <dt>Proyeksi dapat ditindak</dt>
                <dd>{data.reviewDiagnostics.actionableProjections}</dd>
                <dt>Selesai via Telegram</dt>
                <dd>{data.reviewDiagnostics.resolvedTelegram}</dd>
                <dt>Selesai via Web</dt>
                <dd>{data.reviewDiagnostics.resolvedWeb}</dd>
                <dt>Selesai via Sistem</dt>
                <dd>{data.reviewDiagnostics.resolvedSystem}</dd>
                <dt>Gagal kirim terakhir</dt>
                <dd>
                  {data.reviewDiagnostics.latestDeliveryFailureAt
                    ? time(data.reviewDiagnostics.latestDeliveryFailureAt)
                    : "—"}
                </dd>
                <dt>Kelas galat</dt>
                <dd>
                  {data.reviewDiagnostics.latestDeliveryFailureErrorClass ||
                    "—"}
                </dd>
                <dt>Kartu gagal terkirim</dt>
                <dd>{data.reviewDiagnostics.undeliveredReviewCards ?? 0}</dd>
                <dt>Kartu menunggu antrean</dt>
                <dd>{data.reviewDiagnostics.queuedReviewCards ?? 0}</dd>
              </dl>
            </details>
          )}
          <h3>Anggota</h3>
          {data.memberItems?.length ? <Table headers={["Nama", "Email", "Peran", "Status", "Akun"]}>{data.memberItems.map((x) => <tr key={x.id}><td>{x.displayName}</td><td>{x.email}</td><td>{x.role === "OWNER" ? "Pemilik" : "Anggota"}</td><td><Badge value={x.active ? "ACTIVE" : "INACTIVE"} /></td><td>{x.enrolled ? "Aktif" : "Belum diaktifkan"}</td></tr>)}</Table> : <Empty>Tidak ada anggota.</Empty>}
          {pendingOwner && (
            <div className="admin-actions">
              <button className="secondary" onClick={reissue} disabled={reissuing}>{reissuing ? "Membuat undangan…" : "Buat ulang undangan pemilik"}</button>
            </div>
          )}
          {enrolledOwner && (
            <div className="admin-actions">
              <button className="secondary" onClick={resetOwnerPassword} disabled={reissuing}>{reissuing ? "Membuat tautan…" : "Atur ulang kata sandi pemilik"}</button>
            </div>
          )}
          {ownerInvite && <InviteLink key={ownerInvite.link} onDismiss={() => setOwnerInvite(null)} invite={ownerInvite} title={`${ownerInvite.kind === "invite" ? "Undangan baru" : "Tautan atur ulang kata sandi"} untuk ${(pendingOwner || enrolledOwner)?.email || "pemilik"}`} />}
          <h3>Model AI terbaru</h3>
          {data.recentLLMCalls?.length ? <Table headers={["Waktu", "Tugas", "Status", "Latensi"]}>{data.recentLLMCalls.map((x) => <tr key={x.id}><td>{time(x.createdAt)}</td><td>{taskLabel(x.task)}</td><td><Badge value={x.status} /></td><td>{x.durationMs} ms</td></tr>)}</Table> : <Empty>Tidak ada panggilan model AI.</Empty>}
          <h3>Sumber gagal</h3>
          {data.failedSourceEvents?.length ? <Table headers={["Waktu", "Jenis sumber", "Keterangan"]}>{data.failedSourceEvents.map((x) => <tr key={x.id}><td>{time(x.createdAt)}</td><td>{x.sourceType}</td><td>Sumber gagal diproses</td></tr>)}</Table> : <Empty>Tidak ada sumber yang gagal.</Empty>}
          <h3>Audit terbaru</h3>
          {data.recentAudit?.length ? <Table headers={["Waktu", "Aksi", "Jenis objek"]}>{data.recentAudit.map((x) => <tr key={x.id}><td>{time(x.createdAt)}</td><td>{auditActionText(x.action)}</td><td>{entityLabel(x.entityType)}</td></tr>)}</Table> : <Empty>Belum ada audit.</Empty>}
        </>
      )}
    </aside>
  );
}
