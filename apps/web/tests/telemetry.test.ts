import { expect } from "bun:test";
import { gen, property } from "@anomaly/tear/pbt";
import { propTest } from "@anomaly/tear/pbt/bun";
import { screenForPath, trackEvent, trackScreenView } from "../app/lib/telemetry.js";

const SCREENS = ["home", "transactions", "analytics", "wealth", "inbox", "documents", "household", "settings", "admin"];

function referenceScreen(pathname: unknown) {
  if (typeof pathname !== "string") return null;
  if (pathname === "/") return "home";
  const segment = pathname.split("/")[1];
  return SCREENS.includes(segment) && segment !== "home" ? segment : null;
}

const segmentGen = gen.oneOf(
  gen.constantFrom(...SCREENS),
  gen.constantFrom("login", "home", "actions", "reviews", "", "Transactions", "wealth2"),
  gen.string({ minLength: 1, maxLength: 10, charset: "alphanumeric" }),
);
const suffixGen = gen.oneOf(gen.constant(""), gen.constant("/"), gen.constant("/42"), gen.constant("?x=1"), gen.constant("/123e4567?x=1"), gen.constant("/a/b"));

propTest("screenForPath maps only the bounded screen segments", property(segmentGen, suffixGen, (segment, suffix) => {
  expect(screenForPath(`/${segment}${suffix}`)).toBe(referenceScreen(`/${segment}${suffix}`));
}));


const screenGen = gen.oneOf(gen.constantFrom(...SCREENS), gen.constantFrom("nope", "", "Home", "EXFILTRATE", null, undefined));

propTest("trackEvent posts only the allow-listed SCREEN_VIEW pair and swallows failures", property(screenGen, gen.oneOf(gen.constant("SCREEN_VIEW"), gen.constant("EXFILTRATE"), gen.string({ maxLength: 8, charset: "alphanumeric" })), gen.constantFrom("reject", "throw", "ok"), async (screen, action, outcome) => {
  const sent: unknown[] = [];
  const original = globalThis.fetch;
  try {
    globalThis.fetch = ((url: string, init: { body: string }) => {
      if (outcome === "throw") throw new Error("sync failure");
      sent.push([url, JSON.parse(init.body)]);
      return outcome === "reject" ? Promise.reject(new Error("offline")) : Promise.resolve({ ok: true });
    }) as typeof fetch;
    expect(() => trackEvent(screen as string, action)).not.toThrow();
    trackScreenView("/login");
    trackScreenView("/wealth");
    await new Promise(resolve => setTimeout(resolve, 0));
    const expected = outcome === "throw" ? [] : [
      ...(SCREENS.includes(screen as string) && action === "SCREEN_VIEW" ? [["/api/v1/telemetry/events", { screen, action: "SCREEN_VIEW" }] as unknown] : []),
      ["/api/v1/telemetry/events", { screen: "wealth", action: "SCREEN_VIEW" }],
    ];
    expect(sent).toEqual(expected);
  } finally {
    globalThis.fetch = original;
  }
}));

