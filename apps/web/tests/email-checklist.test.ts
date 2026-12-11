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

propTest("renders nothing until the server reports step states", property(gen.constant(0), () => {
  expect(render({ ingress: null, owner: true })).toBe("");
  expect(render({ ingress: { address: null }, owner: true })).toBe("");
  expect(render({ ingress: undefined, owner: false })).toBe("");
  expect(render({ ingress: {}, owner: true })).toBe("");
}));

propTest("checklist states mirror the server steps for owners and members", property(stepsGen, gen.bool(), (steps, owner) => {
  const html = render({ ingress: ingress(steps), owner });
  expect(states(html)).toEqual(steps);
  for (const title of ["Buat alamat", "Tambah pengirim", "Verifikasi penerusan", "Aktifkan"]) {
    expect(html).toMatch(new RegExp(`<b>${title}</b>`));
  }
  expect(html).toContain("Langkah menghubungkan email");
  if (!owner) {
    expect(html).not.toMatch(/href="#notifikasi-bank"|:|<button[^>]*>(Buat alamat|Aktifkan)<\/button>/);
  }
  if (owner && steps.address === "current") expect(html).toMatch(/>Buat alamat<\/button>/);
  if (owner && steps.address !== "current") expect(html).not.toMatch(/>Buat alamat<\/button>/);
  if (owner && steps.activated === "current") expect(html).toMatch(/>Aktifkan<\/button>/);
  if (owner && steps.activated !== "current") expect(html).not.toMatch(/>Aktifkan<\/button>/);
  if (owner && steps.sender === "current") expect(html).toMatch(/href="#notifikasi-bank"/);
  if (steps.activated === "current") expect(html).toMatch(/aria-current="step"/);
}).example([{ address: "current", sender: "blocked", forwarding: "blocked", activated: "blocked" }, true]));

propTest("checklist pins the original scenarios", property(gen.constant(0), () => {
  expect(render({ ingress: null, owner: true })).toBe("");
  expect(render({ ingress: { address: null }, owner: true })).toBe("");

  const created = render({ ingress: ingress({ address: "current", sender: "blocked", forwarding: "blocked", activated: "blocked" }, { address: null, status: null }), owner: true });
  expect(states(created)).toEqual({ address: "current", sender: "blocked", forwarding: "blocked", activated: "blocked" });
  expect(created).toMatch(/>Buat alamat<\/button>/);
  expect(created).not.toMatch(/>Aktifkan<\/button>/);
  expect(created).toMatch(/aria-current="step"/);
  for (const title of ["Buat alamat", "Tambah pengirim", "Verifikasi penerusan", "Aktifkan"]) expect(created).toMatch(new RegExp(`<b>${title}</b>`));

  const sender = render({ ingress: ingress({ address: "done", sender: "current", forwarding: "current", activated: "blocked" }), owner: true });
  expect(states(sender)).toEqual({ address: "done", sender: "current", forwarding: "current", activated: "blocked" });
  expect(sender).toMatch(/href="#notifikasi-bank"/);
  expect(sender).toMatch(/href="#provider-finansial"/);
  expect(sender).toMatch(/Tambahkan pengirim terlebih dahulu\./);
  expect(sender).toMatch(/h_abc@richmod\.link/);
  expect(sender).not.toMatch(/>Aktifkan<\/button>/);

  const activated = render({ ingress: ingress({ address: "done", sender: "done", forwarding: "current", activated: "current" }), owner: true });
  expect(states(activated)).toEqual({ address: "done", sender: "done", forwarding: "current", activated: "current" });
  expect(activated).toMatch(/>Aktifkan<\/button>/);
  expect(activated).not.toMatch(/href="#notifikasi-bank"/);

  const done = render({ ingress: ingress({ address: "done", sender: "done", forwarding: "done", activated: "done" }, { status: "ACTIVE" }), owner: true });
  expect(states(done)).toEqual({ address: "done", sender: "done", forwarding: "done", activated: "done" });
  expect(done).not.toMatch(/<button[^>]*>(Buat alamat|Aktifkan)<\/button>/);
  expect(done).not.toMatch(/aria-current/);

  const member = render({ ingress: ingress({ address: "done", sender: "current", forwarding: "current", activated: "blocked" }), owner: false });
  expect(states(member)).toEqual({ address: "done", sender: "current", forwarding: "current", activated: "blocked" });
  expect(member).not.toMatch(/href="#notifikasi-bank"|>Aktifkan<\/button>|>Buat alamat<\/button>/);
}));

propTest("the Gmail confirmation code and link appear inline for owners only", property(gen.constant(0), () => {
  const forwardingAction = { id: "action-1", title: "Konfirmasi penerusan Gmail", actionUrl: "https://mail-settings.google.com/mail/vf-abc", actionCode: "123456789" };
  const props = { ingress: ingress({ address: "done", sender: "done", forwarding: "current", activated: "current" }, { forwardingAction }) };
  const owner = render({ ...props, owner: true });
  expect(owner).toMatch(/123456789/);
  expect(owner).toMatch(/href="https:\/\/mail-settings\.google\.com\/mail\/vf-abc"[^>]*rel="noopener noreferrer"/);
  expect(owner).toMatch(/Tandai selesai/);
  const member = render({ ...props, owner: false });
  expect(member).not.toMatch(/123456789|mail-settings|Tandai selesai/);
}));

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
