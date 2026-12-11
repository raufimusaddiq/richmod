import { expect } from "bun:test";
import { gen, property } from "@anomaly/tear/pbt";
import { propTest } from "@anomaly/tear/pbt/bun";
import { web1Click, web1CreateWorker, web1SameOriginPath, web1SwSource } from "./support/web1-sw.mjs";

const origin = "https://richmod.test";

const pushPayloadGen = gen.record({
  title: gen.oneOf(gen.constant("Review baru"), gen.constant(""), gen.constant("Richmod")),
  body: gen.oneOf(gen.constant("2 transaksi menunggu tinjauan."), gen.constant(""), gen.constant("x")),
  url: gen.constantFrom("/inbox", "/settings", "https://elsewhere.example/phish", "//elsewhere.example/phish", ""),
  count: gen.int({ min: 0, max: 9 }),
});

propTest("a valid push payload is shown with its own title, body, and target", property(pushPayloadGen, (payload) => {
  return (async () => {
    const worker = web1CreateWorker();
    await worker.dispatch("push", { data: { json: async () => payload } });
    expect(worker.shown.length).toBe(1);
    expect(worker.shown[0].title).toBe(payload.title.trim() ? payload.title : "Richmod");
    expect(worker.shown[0].options.body).toBe(payload.body.trim() ? payload.body : "Ada pembaruan di kotak masuk.");
    expect(worker.shown[0].options.data.url).toBe(web1SameOriginPath(payload.url));
  })();
})
  .example([{ title: "Review baru", body: "2 transaksi menunggu tinjauan.", url: "/inbox", count: 2 }]));

propTest("a push with no body still shows a notification", property(gen.constant(0), async () => {
  const worker = web1CreateWorker();
  await worker.dispatch("push", { data: null });
  expect(worker.shown.length).toBe(1);
  expect(worker.shown[0].title).toBe("Richmod");
  expect(worker.shown[0].options.body).toMatch(/kotak masuk/);
  expect(worker.shown[0].options.data.url).toBe("/inbox");
}));

propTest("a push with malformed JSON still shows a notification", property(gen.constant(0), async () => {
  const worker = web1CreateWorker();
  await worker.dispatch("push", { data: { json: async () => { throw new SyntaxError("Unexpected token <"); } } });
  expect(worker.shown.length).toBe(1);
  expect(worker.shown[0].title).toBe("Richmod");
  expect(worker.shown[0].options.body.length).toBeGreaterThan(0);
}));

propTest("a push with JSON that is not an object still shows a notification", property(gen.constant(0), async () => {
  const worker = web1CreateWorker();
  await worker.dispatch("push", { data: { json: async () => "not-a-payload" } });
  expect(worker.shown.length).toBe(1);
  expect(worker.shown[0].title).toBe("Richmod");
}));

propTest("a chunk fetch is never intercepted and respondWith is never called", property(gen.constant(0), () => {
  const worker = web1CreateWorker();
  expect(worker.listeners.fetch).toBeUndefined();
  let intercepted = false;
  worker.listeners.fetch?.({
    request: new Request("https://richmod.test/assets/main-abc123.js"),
    respondWith() { intercepted = true; },
  });
  expect(intercepted).toBe(false);
}));

const keysGen = gen.array(gen.constantFrom("richmod-static-abc123", "richmod-generations", "unrelated", "richmod-static-xyz"), { maxLength: 5 });

propTest("activation deletes only the abandoned cache stores and opens no new one", property(keysGen, async (keys) => {
  const worker = web1CreateWorker({ keys });
  await worker.activate();
  expect(worker.deleted).toEqual(keys.filter(key => key.startsWith("richmod-static-") || key === "richmod-generations"));
  expect(worker.isClaimed()).toBe(true);
  expect(web1SwSource).not.toMatch(/caches\.open/);
})
  .example([["richmod-static-abc123", "richmod-generations", "unrelated"]]));

const targetGen = gen.oneOf(
  gen.constant("/settings"),
  gen.constant("/inbox"),
  gen.constant("/inbox?view=actions"),
  gen.constant("https://elsewhere.example/phish"),
  gen.constant("//elsewhere.example/phish"),
  gen.constant(`${origin}//attacker.example/path`),
  gen.constant(`${origin}/inbox?view=actions`),
  gen.constant(undefined),
);

propTest("notificationclick opens a window when none is open", property(targetGen, async (target) => {
  const worker = web1CreateWorker({ windows: [] });
  await worker.dispatch("notificationclick", web1Click(target));
  expect(worker.opened).toEqual([web1SameOriginPath(target)]);
  expect(worker.opened.some((value: string) => value.startsWith("//"))).toBe(false);
})
  .example(["/settings"]));

propTest("notificationclick refuses an off-origin target and falls back to the inbox", property(gen.constant(0), async () => {
  const worker = web1CreateWorker({ windows: [] });
  await worker.dispatch("notificationclick", web1Click("https://elsewhere.example/phish"));
  expect(worker.opened).toEqual(["/inbox"]);
}));

propTest("notificationclick treats a protocol-relative target as off-origin", property(gen.constant(0), async () => {
  const worker = web1CreateWorker({ windows: [] });
  await worker.dispatch("notificationclick", web1Click("//elsewhere.example/phish"));
  expect(worker.opened).toEqual(["/inbox"]);
}));

propTest("a same-origin URL with a protocol-relative path falls back to the inbox", property(gen.constant(0), async () => {
  const worker = web1CreateWorker({ windows: [] });
  await worker.dispatch("notificationclick", web1Click(`${origin}//attacker.example/path`));
  expect(worker.opened).toEqual(["/inbox"]);
  expect(worker.opened.some((target: string) => target.startsWith("//"))).toBe(false);
}));

propTest("a same-origin absolute target is reduced to its path", property(gen.constant(0), async () => {
  const worker = web1CreateWorker({ windows: [] });
  await worker.dispatch("notificationclick", web1Click(`${origin}/inbox?view=actions`));
  expect(worker.opened).toEqual(["/inbox?view=actions"]);
}));

propTest("notificationclick without a target opens the inbox", property(gen.constant(0), async () => {
  const worker = web1CreateWorker({ windows: [] });
  await worker.dispatch("notificationclick", web1Click(undefined));
  expect(worker.opened).toEqual(["/inbox"]);
}));

propTest("notificationclick focuses an open window and navigates it to the payload target", property(gen.constant(0), async () => {
  const focused = [];
  const navigated = [];
  const worker = web1CreateWorker({ windows: [{ url: `${origin}/transactions`, focus: async () => focused.push(true), navigate: async url => navigated.push(url) }] });
  const event = web1Click("/settings");
  await worker.dispatch("notificationclick", event);
  expect(event.notification.closed).toBe(true);
  expect(focused).toEqual([true]);
  expect(navigated).toEqual(["/settings"]);
  expect(worker.opened).toEqual([]);
}));

propTest("a protocol-relative path is not navigated to even when a window is open", property(gen.constant(0), async () => {
  const navigated = [];
  const worker = web1CreateWorker({ windows: [{ url: `${origin}/inbox`, focus: async () => {}, navigate: async url => navigated.push(url) }] });
  await worker.dispatch("notificationclick", web1Click(`${origin}//attacker.example/path`));
  expect(navigated).toEqual(["/inbox"]);
  expect(navigated.some((target: string) => target.startsWith("//"))).toBe(false);
}));
