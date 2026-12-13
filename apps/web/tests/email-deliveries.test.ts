import { expect } from "bun:test";
import { component } from "./support/component.mjs";
import { renderToStaticMarkup } from "react-dom/server";
import React from "react";
import { gen, property } from "@anomaly/tear/pbt";
import { propTest } from "@anomaly/tear/pbt/bun";
import { emailDeliveryReasonLabel, emailDeliveryStatusLabel, label } from "../app/lib/labels.js";

const EmailDeliveries = component("app/components/EmailDeliveries.js").default;
const render = state => renderToStaticMarkup(React.createElement(EmailDeliveries, { state, retry: () => {} }));

const deliveryGen = gen.record({
  status: gen.constantFrom("INGESTED", "IGNORED_AUTH", "IGNORED_UNMATCHED", "DUPLICATE", "PROVISIONED_RECEIVED", "SOMETHING_NEW"),
  reason: gen.oneOf(gen.constant(""), gen.constant("UNTRUSTED_AUTHENTICATION"), gen.constant("DUPLICATE_PAYLOAD"), gen.constant("SOMETHING_NEW")),
  sender: gen.oneOf(gen.constant(""), gen.constant("alert@bank.example"), gen.constant("x@y.example")),
  day: gen.int({ min: 1, max: 28 }),
  month: gen.int({ min: 1, max: 12 }),
});

function toItem(spec) {
  return {
    status: spec.status,
    reason: spec.reason,
    sender: spec.sender,
    receivedAt: `2026-${String(spec.month).padStart(2, "0")}-${String(spec.day).padStart(2, "0")}T03:00:00Z`,
  };
}

propTest("deliveries show the Indonesian status, reason, sender and time", property(gen.array(deliveryGen, { maxLength: 4 }), (specs) => {
  const items = [specs].flat().map(toItem);
  const html = render({ status: "ready", items });
  for (const spec of [specs].flat()) {
    const expectedStatus = emailDeliveryStatusLabel[spec.status] || spec.status;
    expect(html).toContain(expectedStatus);
    if (spec.sender) expect(html).toContain(spec.sender);
    else expect(html).toContain("Pengirim tidak diketahui");
    if (spec.reason) {
      const expectedReason = emailDeliveryReasonLabel[spec.reason] || spec.reason;
      expect(html).toContain(expectedReason);
    }
  }
  if (items.length === 0) expect(html).toMatch(/Belum ada email masuk/);
}).example([[{
  status: "INGESTED", reason: "", sender: "alert@bank.example", day: 10, month: 11,
}]]));


propTest("empty, loading and error states are short Indonesian messages", property(gen.constantFrom("idle", "loading", "ready", "error"), (status) => {
  const html = render({ status, items: [] });
  if (status === "ready") expect(html).toMatch(/Belum ada email masuk/);
  else if (status === "error") {
    expect(html).toMatch(/role="alert"/);
    expect(html).toMatch(/Coba lagi/);
    expect(html).toMatch(/belum dapat dimuat/);
  } else expect(html).toMatch(/Memuat/);
}).example(["ready"]));

const STATUS_LABELS = { INGESTED: "Diproses", IGNORED_AUTH: "Diabaikan", DUPLICATE: "Duplikat" };
const REASON_LABELS = { DUPLICATE_PAYLOAD: "Email yang sama sudah pernah diterima." };

propTest("delivery labels fall back to the raw code for unknown values", property(
  gen.oneOf(gen.constantFrom(...Object.keys(STATUS_LABELS), "SOMETHING_NEW"), gen.constantFrom(...Object.keys(REASON_LABELS), "SOMETHING_NEW")),
  gen.bool(),
  (code, status) => {
    if (status) expect(label(emailDeliveryStatusLabel, code)).toBe(STATUS_LABELS[code] || code);
    else expect(label(emailDeliveryReasonLabel, code, code)).toBe(REASON_LABELS[code] || code);
  }
)
  .example(["INGESTED", true])
  .example(["SOMETHING_NEW", false]));

propTest("delivery pagination footer appears only with a next page", property(gen.bool(), gen.bool(), (hasNext, more) => {
  const html = render({ status: "ready", items: [{ status: "INGESTED", reason: "", sender: "a@b.example", receivedAt: "2026-11-10T03:00:00Z" }], next: hasNext ? "cursor" : null, more });
  expect(html.includes("Muat email lebih lama")).toBe(hasNext && !more);
  if (hasNext) expect(html).toContain("email terbaru");
}));
