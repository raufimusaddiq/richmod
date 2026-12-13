export const wealthTypeLabel = { BANK: "Bank", CASH: "Tunai", EWALLET: "Dompet digital", MUTUAL_FUND: "Reksa dana", GOLD: "Emas", BROKERAGE: "Rekening efek", DEPOSIT: "Deposito", CRYPTO: "Kripto", LOAN: "Pinjaman", OTHER: "Lainnya" };
export const usageRoleLabel = { TRANSACTIONAL: "Transaksional", SAVINGS: "Tabungan", INVESTMENT: "Investasi", OTHER: "Lainnya" };
export const sideLabel = { ASSET: "Aset", LIABILITY: "Kewajiban" };
export const relationshipLabel = { OWN_ACCOUNT: "Rekening sendiri", HOUSEHOLD_ACCOUNT: "Rekening keluarga", INVESTMENT_ACCOUNT: "Investasi / RDN", OTHER: "Lainnya" };
export const capabilityLabel = { CASH_MOVEMENT: "Pergerakan dana", WEALTH_VALUE: "Nilai aset / portfolio" };
export const financialSourceStatusLabel = { ACTIVE: "Aktif", DISABLED: "Dinonaktifkan", DRAFT: "Belum aktif", PROVISIONED: "Menunggu aktivasi" };
export const emailDeliveryStatusLabel = { INGESTED: "Diproses", IGNORED_AUTH: "Diabaikan", IGNORED_UNMATCHED: "Diabaikan", DUPLICATE: "Duplikat", PROVISIONED_RECEIVED: "Diterima sebelum aktivasi" };
export const emailDeliveryReasonLabel = { UNTRUSTED_AUTHENTICATION: "Pengirim tidak lolos verifikasi autentikasi email.", TRUSTED_AUTHSERV_UNCONFIGURED: "Verifikasi autentikasi belum dikonfigurasi di server.", UNMATCHED_SENDER: "Pengirim tidak cocok dengan daftar pengirim tepercaya.", DUPLICATE_PAYLOAD: "Email yang sama sudah pernah diterima." };

export const documentTypeLabels = {
  RECEIPT: "Struk",
  PAYSLIP: "Slip gaji",
  BANK_TRANSACTION_SCREENSHOT: "Tangkapan layar transaksi bank",
  TRANSFER_PROOF: "Bukti transfer",
  EWALLET_SCREENSHOT: "Tangkapan layar dompet digital",
  BILL_OR_INVOICE: "Tagihan atau faktur",
  TRANSACTION_HISTORY_SCREENSHOT: "Riwayat transaksi",
  WEALTH_OBSERVATION: "Saldo kekayaan",
  OTHER_FINANCIAL_DOCUMENT: "Dokumen keuangan lain",
  NON_FINANCIAL_OR_UNSUPPORTED: "Bukan dokumen keuangan",
  TRANSACTION_SCREENSHOT: "Bukti transaksi",
};

export function label(map, value, fallback = "") {
  return map[value] || value || fallback;
}

export function labels(map, values) {
  return (values || []).map(value => label(map, value)).join(", ");
}

export const auditActionLabel = {
  ADMIN_USER_ACTIVATE: "Pengguna diaktifkan",
  ADMIN_USER_DEACTIVATE: "Pengguna dinonaktifkan",
  ADMIN_GRANT_SUPERADMIN: "Akses super admin diberikan",
  ADMIN_REVOKE_SUPERADMIN: "Akses super admin dicabut",
  ADMIN_CREATE_HOUSEHOLD: "Keluarga dibuat",
  ADMIN_REISSUE_OWNER_INVITE: "Undangan pemilik diterbitkan ulang",
  ADMIN_RESET_OWNER_PASSWORD: "Kata sandi pemilik diatur ulang",
  MEMBER_DEACTIVATED: "Anggota dinonaktifkan",
  ACCOUNT_DEACTIVATED: "Akun dinonaktifkan",
  CREATE: "Transaksi dibuat",
  CREATE_FROM_BANK_EMAIL: "Dibuat dari email bank",
  UPDATE: "Transaksi diperbarui",
  UPDATE_DETAILS: "Detail transaksi diubah",
  UPDATE_REVIEW_DETAIL: "Detail tinjauan diperbarui",
  UPDATE_REVIEW_FACTS: "Fakta tinjauan diperbarui",
  RESOLVE_REVIEW: "Tinjauan diselesaikan",
  RESOLVE_DOCUMENT_REVIEW: "Tinjauan dokumen diselesaikan",
  CONFIRM_REVIEW: "Tinjauan dikonfirmasi",
  REJECT_REVIEW: "Tinjauan ditolak",
  MERGE_REVIEW: "Digabung dengan transaksi lain",
  MERGE_EXISTING: "Digabung dengan transaksi yang ada",
  REVERSE_MERGE: "Penggabungan dibatalkan",
  CLASSIFY_TRANSFER: "Transfer diklasifikasikan",
  CONFIRM_NEW_TRANSFER: "Transfer baru dikonfirmasi",
  TELEGRAM_CONFIRMED: "Dikonfirmasi lewat Telegram",
  TELEGRAM_REJECTED: "Ditolak lewat Telegram",
  TELEGRAM_MERGE_REVIEW: "Digabung lewat Telegram",
  CONFIRMED: "Transaksi dikonfirmasi",
  VOIDED: "Transaksi diabaikan",
  IGNORE: "Diabaikan",
  AUTO_CONFIRM_SCREENSHOT_ROW: "Baris tangkapan layar dikonfirmasi otomatis",
  CREATE_FROM_TELEGRAM: "Dibuat dari Telegram",
  CREATE_SCREENSHOT_REVIEW: "Tinjauan tangkapan layar dibuat",
  LINK_BANK_EMAIL_EVIDENCE: "Bukti email bank ditautkan",
  LINK_RECEIPT_EVIDENCE: "Bukti struk ditautkan",
  LINK_SCREENSHOT_EVIDENCE: "Bukti tangkapan layar ditautkan",
  AUTO_CONFIRM_RECEIPT: "Struk dikonfirmasi otomatis",
  CREATE_RECEIPT_REVIEW: "Tinjauan struk dibuat",
  CREATE_FROM_PAYSLIP: "Dibuat dari slip gaji",
  REMEMBER_MERCHANT: "Tempat transaksi diingat",
  EDIT_TRANSACTION: "Transaksi diubah",
  CONFIRM_PENDING_BATCH: "Kumpulan transaksi tertunda dikonfirmasi",
  REVIEW_DISTINCT_EVENT: "Ditinjau sebagai kejadian terpisah",
  REVIEW_INCOME_CHOICE: "Pilihan pemasukan ditinjau",
  STAGE_EVIDENCE_DISPUTE: "Sengketa bukti diajukan",
  SET_SCREENSHOT_AMOUNT: "Jumlah dari tangkapan layar ditetapkan",
  REOPEN_LEGACY_UNCATEGORIZED: "Transaksi lama tanpa kategori dibuka kembali",
  ROLLBACK_REOPEN_LEGACY_UNCATEGORIZED: "Pembukaan kembali transaksi lama dibatalkan",
};

export function auditActionText(action) {
  if (!action) return "—";
  const code = String(action).trim().toUpperCase().replace(/[\s-]+/g, "_");
  return auditActionLabel[action] || auditActionLabel[code] || humanizeCode(action);
}

export const snapshotSourceLabel = { MANUAL: "Input manual", DOCUMENT: "Dokumen", SYSTEM: "Sistem" };

export const actorLabel = { USER: "Pengguna", SYSTEM: "Sistem", WORKER: "Sistem otomatis", TELEGRAM: "Telegram", TELEGRAM_CALLBACK: "Telegram", WEB: "Web", ADMIN: "Admin" };

export const evidenceTypeLabel = {
  BANK_EMAIL: "Email bank",
  FINANCIAL_EMAIL: "Email penyedia keuangan",
  TELEGRAM_REVIEW_REPLY: "Balasan tinjauan Telegram",
  TELEGRAM_CALLBACK: "Tombol Telegram",
  TELEGRAM_TEXT: "Pesan Telegram",
  TELEGRAM_IMAGE: "Gambar Telegram",
  MANUAL_ENTRY: "Input manual",
  WEB_MANUAL: "Input web",
  WEB_IMAGE: "Dokumen web",
  PAYSLIP_IMAGE: "Slip gaji",
  RECEIPT_IMAGE: "Struk",
  TRANSACTION_SCREENSHOT: "Bukti transaksi",
  BANK_TRANSACTION_SCREENSHOT: "Tangkapan layar transaksi bank",
  EWALLET_SCREENSHOT: "Tangkapan layar dompet digital",
  TRANSACTION_HISTORY_SCREENSHOT: "Riwayat transaksi",
};

export function humanizeCode(value, fallback = "Tindakan lain") {
  const key = String(value ?? "").trim().toUpperCase().replace(/[\s-]+/g, "_");
  return knownCodeLabel[key] || fallback;
}

const knownCodeLabel = { ...evidenceTypeLabel, ...auditActionLabel, ...actorLabel, BANK_EMAIL: "Email bank", TELEGRAM_TEXT: "Pesan Telegram", TELEGRAM_IMAGE: "Gambar Telegram", WEB_MANUAL: "Input web", WEB_IMAGE: "Dokumen web", MANUAL_ENTRY: "Input manual", FINANCIAL_EMAIL: "Email finansial", PAYSLIP_IMAGE: "Slip gaji", RECEIPT_IMAGE: "Struk", TRANSACTION_SCREENSHOT: "Bukti transaksi", BANK_TRANSACTION_SCREENSHOT: "Tangkapan layar transaksi bank", EWALLET_SCREENSHOT: "Tangkapan layar dompet digital", TRANSACTION_HISTORY_SCREENSHOT: "Riwayat transaksi", TELEGRAM_REVIEW_REPLY: "Balasan tinjauan Telegram", TELEGRAM_CALLBACK: "Tombol Telegram" };

export const actorText = value => actorLabel[value] || (value ? humanizeCode(value, "Pelaku lain") : "—");
export const evidenceTypeText = value => evidenceTypeLabel[value] || humanizeCode(value, "Sumber pencatatan");
