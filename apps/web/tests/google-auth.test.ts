import { expect } from "bun:test";
import { gen, property } from "@anomaly/tear/pbt";
import { propTest } from "@anomaly/tear/pbt/bun";
import { GOOGLE_INVITE_START_PATH, googleLoginErrorMessage, googleStartHref } from "../app/lib/authErrors.js";

const KNOWN = {
  invite_required: /menunggu aktivasi undangan/,
  google_email_mismatch: /Email Google tidak cocok/,
  invite_invalid: /kedaluwarsa atau tidak berlaku/,
  google_denied: /^Masuk dengan Google dibatalkan\.$/,
  google_unavailable: /belum tersedia/,
  google_failed: /^Masuk dengan Google belum berhasil\. Coba lagi\.$/,
};
const FALLBACK = "Tidak dapat masuk saat ini. Coba lagi.";

propTest("googleLoginErrorMessage maps known codes, falls back, stays empty for none", property(gen.string({ minLength: 0, maxLength: 24, charset: "ascii_printable" }), (code) => {
  const message = googleLoginErrorMessage(code);
  if (!code) expect(message).toBe("");
  else if (Object.hasOwn(KNOWN, code)) expect(message).toMatch(KNOWN[code]);
  else expect(message).toBe(FALLBACK);
})
  .example(["invite_required"])
  .example(["google_email_mismatch"])
  .example(["invite_invalid"])
  .example(["google_denied"])
  .example(["google_unavailable"])
  .example(["google_failed"])
  .example(["surprise"])
  .example(["constructor"])
  .example([""]));

propTest("googleLoginErrorMessage pins the original cases", property(gen.constant(0), () => {
  expect(googleLoginErrorMessage(null)).toBe("");
  expect(googleLoginErrorMessage(undefined)).toBe("");
  expect(googleLoginErrorMessage("google_denied")).toBe("Masuk dengan Google dibatalkan.");
  expect(googleLoginErrorMessage("google_failed")).toBe("Masuk dengan Google belum berhasil. Coba lagi.");
}));

propTest("googleStartHref is constant and never takes a token", property(gen.string({ minLength: 8, maxLength: 32, charset: "ascii_printable" }), (token) => {
  const href = googleStartHref(token);
  expect(href).toBe("/api/v1/auth/google/start");
  expect(href.includes(token)).toBe(false);
  expect(googleStartHref()).toBe(href);
})
  .example(["abc-DEF_123"]));

propTest("google invite start path is the invite endpoint", property(gen.constant(0), () => {
  expect(GOOGLE_INVITE_START_PATH).toBe("/api/v1/auth/google/invite");
  expect(googleStartHref()).toBe("/api/v1/auth/google/start");
}));
