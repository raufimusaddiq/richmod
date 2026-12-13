const tasks = {
  PROCESS_TELEGRAM_CALLBACK: "Proses pilihan Telegram",
  PROCESS_TELEGRAM_CARD_ANSWER: "Proses jawaban Telegram",
  SEND_TELEGRAM_MESSAGE: "Kirim pesan Telegram",
  EDIT_TELEGRAM_MESSAGE: "Ubah pesan Telegram",
  RETIRE_TELEGRAM_REVIEW_CARD: "Tutup kartu tinjauan Telegram",
  EXPIRE_UBAH_BUTTON: "Nonaktifkan tombol Ubah",
  COMPLETE_BANK_REVIEW: "Selesaikan tinjauan bank",
  FETCH_TELEGRAM_IMAGE: "Ambil gambar Telegram",
  GENERATE_CYCLE_RESIDUAL_REVIEW: "Buat tinjauan sisa siklus gaji",
  PROJECT_TELEGRAM_REVIEW: "Siapkan tinjauan Telegram",
  PROCESS_DOCUMENT: "Proses dokumen",
  PROCESS_PAYSLIP: "Proses slip gaji",
  PROCESS_RECEIPT: "Proses struk",
  PROCESS_TRANSACTION_SCREENSHOT: "Proses tangkapan layar transaksi",
  GENERATE_INSIGHT: "Buat pembahasan",
  PROCESS_BANK_EMAIL: "Proses email bank",
  PROCESS_FINANCIAL_EMAIL: "Proses email keuangan",
  PROCESS_FINANCIAL_EMAIL_PREVIEW: "Uji email keuangan",
  BANK_EXTRACTION: "Baca transaksi bank",
  DOCUMENT_EXTRACTION: "Baca dokumen",
  DOCUMENT_REPAIR: "Periksa ulang dokumen",
  FINANCIAL_EMAIL_EXTRACTION: "Baca email keuangan",
  AGENT_TEXT: "Susun jawaban",
  AGENT_TOOLS: "Jalankan alat bantu",
};

const lanes = { INTERACTIVE: "Interaktif", DETERMINISTIC: "Berdasarkan aturan", DEFAULT: "Bawaan", BACKGROUND: "Latar belakang" };
const entities = { USER: "Pengguna", ACCOUNT: "Akun", HOUSEHOLD: "Keluarga", HOUSEHOLD_MEMBER: "Anggota keluarga", TRANSACTION: "Transaksi", DOCUMENT: "Bukti", REVIEW_ITEM: "Tinjauan", WEALTH_ACCOUNT: "Akun kekayaan", WEALTH_SNAPSHOT: "Catatan kekayaan", CATEGORY: "Kategori", SALARY_CYCLE: "Siklus gaji" };
const events = { JOB_RETRY: "Tugas diulang", JOB_FAILED: "Tugas gagal", LLM_FAILED: "Model AI gagal", SOURCE_FAILED: "Sumber gagal" };

export const eventLabel = type => events[type] || "Kejadian tercatat";
export const taskLabel = type => tasks[type] || "Tugas lain";
export const laneLabel = lane => lanes[lane] || "Jalur lain";
export const entityLabel = type => entities[String(type).toUpperCase()] || "Objek lain";
