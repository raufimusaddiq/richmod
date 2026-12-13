import { expect, test } from "bun:test";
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

test("a push with no body still shows a notification", async () => {
  const worker = web1CreateWorker();
  await worker.dispatch("push", { data: null });
  expect(worker.shown.length).toBe(1);
  expect(worker.shown[0].title).toBe("Richmod");
  expect(worker.shown[0].options.body).toMatch(/kotak masuk/);
  expect(worker.shown[0].options.data.url).toBe("/inbox");
});

test("a push with malformed JSON still shows a notification", async () => {
  const worker = web1CreateWorker();
  await worker.dispatch("push", { data: { json: async () => { throw new SyntaxError("Unexpected token <"); } } });
  expect(worker.shown.length).toBe(1);
  expect(worker.shown[0].title).toBe("Richmod");
  expect(worker.shown[0].options.body.length).toBeGreaterThan(0);
});

test("a push with JSON that is not an object still shows a notification", async () => {
  const worker = web1CreateWorker();
  await worker.dispatch("push", { data: { json: async () => "not-a-payload" } });
  expect(worker.shown.length).toBe(1);
  expect(worker.shown[0].title).toBe("Richmod");
});

test("a chunk fetch is never intercepted and respondWith is never called", () => {
  const worker = web1CreateWorker();
  expect(worker.listeners.fetch).toBeUndefined();
  let intercepted = false;
  worker.listeners.fetch?.({
    request: new Request("https://richmod.test/assets/main-abc123.js"),
    respondWith() { intercepted = true; },
  });
  expect(intercepted).toBe(false);
});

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

const clickTargetGen = gen.oneOf(
  gen.constant("/settings"),
  gen.constant("/inbox?view=actions"),
  gen.constant("https://elsewhere.example/phish"),
  gen.constant("//elsewhere.example/phish"),
  gen.constant(`${origin}//attacker.example/path`),
  gen.constant(`${origin}/inbox?view=actions`),
  gen.constant(undefined),
  gen.constant(""),
);

propTest("notificationclick never opens an off-origin or protocol-relative URL and always lands same-origin", property(clickTargetGen, async (target) => {
  const worker = web1CreateWorker({ windows: [] });
  await worker.dispatch("notificationclick", web1Click(target));
  expect(worker.opened.length).toBe(1);
  const opened = worker.opened[0];
  expect(opened.startsWith("//")).toBe(false);
  expect(opened.startsWith("http")).toBe(false);
  expect(opened.startsWith("/")).toBe(true);
  if (target === undefined || target === "" || target === "https://elsewhere.example/phish" || target === "//elsewhere.example/phish" || target === `${origin}//attacker.example/path`) {
    expect(opened).toBe("/inbox");
  } else if (typeof target === "string" && target.startsWith(origin)) {
    expect(opened).toBe(target.slice(origin.length));
  } else {
    expect(opened).toBe(target);
  }
}));

propTest("notificationclick focuses an open window and navigates it same-origin only", property(clickTargetGen, async (target) => {
  const focused = [];
  const navigated = [];
  const worker = web1CreateWorker({ windows: [{ url: `${origin}/transactions`, focus: async () => focused.push(true), navigate: async url => navigated.push(url) }] });
  const event = web1Click(target);
  await worker.dispatch("notificationclick", event);
  expect(event.notification.closed).toBe(true);
  expect(focused).toEqual([true]);
  expect(navigated.length).toBe(1);
  const landed = navigated[0];
  expect(landed.startsWith("//")).toBe(false);
  expect(landed.startsWith("http")).toBe(false);
  expect(landed.startsWith("/")).toBe(true);
  expect(worker.opened).toEqual([]);
}));

test("notificationclick without a target opens the inbox", async () => {
  const worker = web1CreateWorker({ windows: [] });
  await worker.dispatch("notificationclick", web1Click(undefined));
  expect(worker.opened).toEqual(["/inbox"]);
});
