import { expect } from "bun:test";
import { component } from "./support/component.mjs";
import { renderToStaticMarkup } from "react-dom/server";
import React from "react";
import { gen, property } from "@anomaly/tear/pbt";
import { propTest } from "@anomaly/tear/pbt/bun";

const { EmailOnboardingChecklist } = component("app/components/SettingsPanels.js");
const render = props => renderToStaticMarkup(React.createElement(EmailOnboardingChecklist, props));
const states = html => Object.fromEntries([...html.matchAll(/data-step="(\w+)" data-state="(\w+)"/g)].map(match => [match[1], match[2]]));
const ingress = (steps, extra = {}) => ({ address: "h_abc@richmod.link", status: "PROVISIONED", forwardingAction: null, steps, ...extra });

const stepStateGen = gen.constantFrom("done", "current", "blocked");
const stepsGen = gen.record({
  address: stepStateGen,
  sender: stepStateGen,
  forwarding: stepStateGen,
  activated: stepStateGen,
});

propTest("renders nothing until the server reports step states", property(gen.oneOf(
  gen.record({ ingress: gen.constant(null), owner: gen.bool() }),
  gen.record({ ingress: gen.constant({ address: null }), owner: gen.bool() }),
  gen.record({ ingress: gen.constant({}), owner: gen.bool() }),
  gen.constant({ ingress: undefined, owner: false }),
), (props) => {
  expect(render(props)).toBe("");
})
  .example([{ ingress: null, owner: true }])
  .example([{ ingress: {}, owner: false }]));

propTest("checklist states mirror the server steps for owners and members", property(stepsGen, gen.bool(), (steps, owner) => {
  const html = render({ ingress: ingress(steps), owner });
  if (Object.values(steps).every(state => state === "done")) {
    expect(html).toContain("Email aktif");
    expect(html).not.toMatch(/data-step=|<button|h_abc@richmod\.link/);
    return;
  }
  expect(states(html)).toEqual(steps);
  for (const title of ["Buat alamat", "Tambah pengirim", "Verifikasi penerusan", "Aktifkan"]) {
    expect(html).toMatch(new RegExp(`<b>${title}</b>`));
  }
  expect(html).toContain("Langkah menghubungkan email");
  if (!owner) {
    expect(html).not.toMatch(/href="#notifikasi-bank"|<button[^>]*>(Buat alamat|Aktifkan)<\/button>/);
  }
  if (owner && steps.address === "current") expect(html).toMatch(/>Buat alamat<\/button>/);
  if (owner && steps.address !== "current") expect(html).not.toMatch(/>Buat alamat<\/button>/);
  if (owner && steps.activated === "current") expect(html).toMatch(/>Aktifkan<\/button>/);
  if (owner && steps.activated !== "current") expect(html).not.toMatch(/>Aktifkan<\/button>/);
  if (owner && steps.sender === "current") expect(html).toMatch(/href="#notifikasi-bank"/);
  if (steps.activated === "current") expect(html).toMatch(/aria-current="step"/);
}).example([{ address: "current", sender: "blocked", forwarding: "blocked", activated: "blocked" }, true])
  .example([{ address: "done", sender: "done", forwarding: "done", activated: "done" }, true]));


propTest("forwarding confirmation stays owner-only across generated actions", property(gen.record({
  code: gen.string({ minLength: 4, maxLength: 9, charset: "alphanumeric" }),
  urlPath: gen.string({ minLength: 1, maxLength: 8, charset: "alphanumeric" }),
  owner: gen.bool(),
}), (value) => {
  const forwardingAction = {
    id: "action-1",
    title: "Konfirmasi penerusan Gmail",
    actionUrl: `https://mail-settings.google.com/mail/vf-${value.urlPath}`,
    actionCode: value.code,
  };
  const html = render({ ingress: ingress({ address: "done", sender: "done", forwarding: "current", activated: "current" }, { forwardingAction }), owner: value.owner });
  expect(html.includes(value.code)).toBe(value.owner);
  expect(html.includes("Tandai selesai")).toBe(value.owner);
  if (value.owner) {
    expect(html).toMatch(/href="https:\/\/mail-settings\.google\.com\/mail\/vf-[^"]*"[^>]*rel="noopener noreferrer"/);
  } else {
    expect(html).not.toMatch(/mail-settings/);
  }
}));

propTest("aria-current marks only the current step", property(stepsGen, (steps) => {
  const html = render({ ingress: ingress(steps), owner: true });
  const currentCount = Object.values(steps).filter(state => state === "current").length;
  const marked = (html.match(/aria-current="step"/g) || []).length;
  expect(marked).toBe(currentCount);
}));
