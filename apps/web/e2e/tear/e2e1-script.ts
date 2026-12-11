import { choice, expect, test, type Choice } from "@anomaly/tear/mbt";
import { makeHostForViewport } from "./support/host.ts";
import { resolveToPart } from "./support/fakeApi.ts";

export type WebAction =
  | { kind: "start"; mode: "one"; name: string }
  | { kind: "startAll" }
  | { kind: "next" }
  | { kind: "goto"; url: string }
  | { kind: "reload" }
  | { kind: "click"; sel: string; nth?: number; optional?: boolean }
  | { kind: "fill"; sel: string; value: string; optional?: boolean }
  | { kind: "press"; key: string; times?: number }
  | { kind: "focus"; sel: string }
  | { kind: "hover"; sel: string; nth?: number }
  | { kind: "mouseHover"; sel: string; nth?: number }
  | { kind: "wait"; sel: string; optional?: boolean }
  | { kind: "waitFor"; expr: string }
  | { kind: "waitGone"; sel: string }
  | { kind: "eval"; key: string; expr: string }
  | { kind: "probe"; key: string; expr: string }
  | { kind: "count"; key: string; prefix: string }
  | { kind: "upload"; sel: string; name: string; mimeType: string; base64: string }
  | { kind: "flag"; set?: Record<string, unknown>; unset?: string[] }
  | { kind: "advanceTime"; ms: number };

export type Step = { act: WebAction; whilePending?: boolean; pendingPath?: string; whileHeld?: boolean };

export type Req = { pathname: string; query: Map<string, string>; method: string; body: any };

export type CaseDef = {
  name: string;
  viewports?: readonly string[];
  hold?: readonly string[];
  holdFrom?: number;
  setup?: (state: State) => void;
  resolve?: (req: Req, state: State) => any;
  probes?: Record<string, (value: any, state: State) => void>;
  steps: readonly Step[];
  assert: (snap: any, obs: Record<string, any>, state: State, host: string) => void;
};

export type State = {
  plan: Array<{ name: string; host: string }> | null;
  index: number;
  step: number;
  obs: Record<string, any>;
  flags: Record<string, any>;
  seen: Array<{ id: string; method: string; path: string }>;
};

export type Act =
  | Record<string, WebAction>
  | { env: { kind: "advance"; by: { ms: number } } };

export function makeState(): State {
  return { plan: null, index: 0, step: 0, obs: {}, flags: {}, seen: [] };
}

export function pathOf(call: { path: string }) {
  return call.path.split("?")[0] ?? call.path;
}

export function requestOf(call: { path: string; method: string; body?: any }): Req {
  const [pathname, search = ""] = String(call.path).split("?", 2);
  const query = new Map<string, string>();
  if (search) for (const [key, value] of new URLSearchParams(search)) query.set(key, value);
  return { pathname, query, method: call.method, body: call.body ?? null };
}

function viewportsOf(c: CaseDef) {
  return c.viewports ?? ["desktop"];
}

export function makeWebHost(name: string, observe: (page: any) => Promise<any>) {
  return makeHostForViewport(name, {
    url: "/",
    act: async (page: any, a: WebAction, ctx: any) => {
      try {
        if (a.kind === "goto") {
          await page.goto(new URL(a.url, ctx.appUrl).href, { waitUntil: "domcontentloaded" });
          return { navigated: a.url };
        }
        if (a.kind === "reload") {
          await page.reload({ waitUntil: "domcontentloaded" });
          return { reloaded: true };
        }
        if (a.kind === "click") {
          const locator = page.locator(a.sel).nth(a.nth ?? 0);
          if (!(await locator.count().catch(() => 0))) return { clicked: false };
          await locator.click({ timeout: 20000 });
          return { clicked: true };
        }
        if (a.kind === "fill") {
          const locator = page.locator(a.sel).first();
          if (!(await locator.count().catch(() => 0))) return { filled: false };
          await locator.fill(a.value, { timeout: 20000 });
          return { filled: true };
        }
        if (a.kind === "press") {
          const times = a.times ?? 1;
          for (let index = 0; index < times; index += 1) await page.keyboard.press(a.key);
          return { pressed: a.key, times };
        }
        if (a.kind === "focus") {
          await page.locator(a.sel).first().focus({ timeout: 20000 });
          return { focused: true };
        }
        if (a.kind === "hover") {
          await page.locator(a.sel).nth(a.nth ?? 0).hover({ timeout: 20000 });
          return { hovered: true };
        }
        if (a.kind === "mouseHover") {
          const box = await page.locator(a.sel).nth(a.nth ?? 0).boundingBox({ timeout: 20000 });
          if (!box) return { moved: false };
          await page.mouse.move(box.x + box.width / 2, box.y + box.height / 2);
          return { moved: true };
        }
        if (a.kind === "wait") {
          try {
            await page.waitForSelector(a.sel, { timeout: 20000, state: "visible" });
            return { found: true };
          } catch {
            return { found: false };
          }
        }
        if (a.kind === "waitGone") {
          try {
            await page.waitForSelector(a.sel, { timeout: 20000, state: "detached" });
            return { gone: true };
          } catch {
            return { gone: false };
          }
        }
        if (a.kind === "waitFor") {
          await page.waitForFunction(a.expr, undefined, { timeout: 20000, polling: 100 });
          return { ok: true };
        }
        if (a.kind === "eval") {
          return { value: await page.evaluate(a.expr) };
        }
        if (a.kind === "upload") {
          await page.locator(a.sel).first().setInputFiles({ name: a.name, mimeType: a.mimeType, buffer: Buffer.from(a.base64, "base64") });
          return { uploaded: true };
        }
        return {};
      } catch (error: any) {
        return { error: String(error?.message ?? error).slice(0, 300) };
      }
    },
    observe,
  });
}

function byName(cases: readonly CaseDef[], name: string) {
  const found = cases.find((c) => c.name === name);
  if (!found) throw new Error(`unknown case ${name}`);
  return found;
}

export function makeScriptedTest(options: {
  id: string;
  hosts: Record<string, any>;
  cases: readonly CaseDef[];
  resolveBase: (req: Req) => any;
  reset?: () => void;
  maxSteps?: number;
}) {
  const { id, hosts, cases, resolveBase, reset } = options;
  const begin = (state: State) => {
    reset?.();
    const entry = state.plan?.[state.index];
    if (entry) byName(cases, entry.name).setup?.(state);
  };

  const resolveFor = (state: State, call: any) => {
    const req = requestOf(call);
    const entry = state.plan?.[state.index];
    const def = entry ? byName(cases, entry.name) : null;
    const custom = def?.resolve?.(req, state);
    return custom !== undefined ? resolveToPart(custom) : resolveBase(req);
  };

  const held = (state: State, path: string) => {
    const entry = state.plan?.[state.index];
    if (!entry) return false;
    const def = byName(cases, entry.name);
    if (state.step < (def.holdFrom ?? 0)) return false;
    const holds = def.hold ?? [];
    const released: string[] = state.flags.released ?? [];
    return holds.some((entry) => path.startsWith(entry)) && !released.some((entry) => path.startsWith(entry));
  };

  return test<Act, State>({
    id,
    hosts,
    services: ["api"],
    links: Object.fromEntries(Object.keys(hosts).map((name) => [name, ["api"]])),
    horizonMs: 0,
    maxSteps: options.maxSteps ?? 4000,
    state: () => makeState(),
    choices(w): Choice<Act>[] {
      const s = w.state as State;
      const out: Choice<Act>[] = [];
      if (!s.plan) {
        for (const c of cases) out.push(choice({ [viewportsOf(c)[0]!]: { kind: "start", mode: "one", name: c.name } } as Act, 1));
        out.push(choice({ [Object.keys(hosts)[0]!]: { kind: "startAll" } } as Act, 8));
      } else {
        const entry = s.plan[s.index];
        if (entry) {
          const c = byName(cases, entry.name);
          const step = c.steps[s.step];
          if (step) {
            const openCalls = (w.calls as any[]).filter((call) => !held(s, pathOf(call)));
            const can = step.whileHeld
              ? openCalls.length === 0
              : step.whilePending
                ? step.pendingPath
                  ? w.calls.some((call: any) => String(call.path).startsWith(step.pendingPath!))
                  : w.calls.length > 0
                : w.calls.length === 0;
            if (can) out.push(choice({ [entry.host]: step.act } as Act, 6));
            else if (w.calls.length === 0) out.push(choice({ [entry.host]: { kind: "stuck" } } as Act, 1));
          } else if (w.calls.length === 0) {
            out.push(choice({ [entry.host]: { kind: "next" } } as Act, 6));
          }
        }
      }
      const open = (w.calls as any[]).filter((call) => !held(s, pathOf(call)));
      const entryNow = s.plan?.[s.index];
      const stepNow = entryNow ? byName(cases, entryNow.name).steps[s.step] : undefined;
      if (entryNow && (w.calls as any[]).length > 0 && open.length === 0 && stepNow && !stepNow.whilePending && !stepNow.whileHeld) {
        out.push(choice({ [entryNow.host]: { kind: "stuck" } } as Act, 1));
      }
      if (open.length > 0) out.push(choice({ [s.plan?.[s.index]?.host ?? Object.keys(hosts)[0]!]: { kind: "replyAll" } } as Act, 10));
      return out;
    },
    act(w, action) {
      const s = w.state as State;
      for (const call of w.calls as any) {
        if (!s.seen.some((x) => x.id === call.id)) s.seen.push({ id: call.id, method: call.method, path: call.path });
      }
      const webKey = Object.keys(action).find((key) => key in hosts && key !== "env" && key !== "api");
      if (webKey) {
        const host = webKey;
        const rest = (action as any)[webKey] as WebAction;
        if (rest.kind === "start") {
          s.plan = viewportsOf(byName(cases, rest.name)).map((h) => ({ name: rest.name, host: h }));
          s.index = 0;
          s.step = 0;
          s.obs = {};
          s.flags = {};
          s.seen = [];
          begin(s);
          return;
        }
        if (rest.kind === "startAll") {
          s.plan = cases.flatMap((c) => viewportsOf(c).map((h) => ({ name: c.name, host: h })));
          s.index = 0;
          s.step = 0;
          s.obs = {};
          s.flags = {};
          s.seen = [];
          begin(s);
          return;
        }
        if (rest.kind === "next") {
          s.index += 1;
          s.step = 0;
          s.obs = {};
          s.flags = {};
          begin(s);
          return;
        }
        if (rest.kind === "flag") {
          s.step += 1;
          for (const [key, value] of Object.entries(rest.set ?? {})) s.flags[key] = value;
          for (const key of rest.unset ?? []) delete s.flags[key];
          if (rest.set?.release) {
            const released: string[] = s.flags.released ?? [];
            if (!released.includes(String(rest.set.release))) released.push(String(rest.set.release));
            s.flags.released = released;
          }
          return;
        }
        if (rest.kind === "replyAll") {
          for (const call of w.calls as any[]) {
            if (held(s, pathOf(call))) continue;
            w.services.api.reply(call.id, resolveFor(s, call) as never);
          }
          return;
        }
        if (rest.kind === "advanceTime") {
          s.step += 1;
          w.env.advance(rest.ms);
          return;
        }
        if (rest.kind === "count") {
          s.step += 1;
          s.flags[rest.key] = s.seen.filter((x) => x.path.startsWith(rest.prefix)).map((x) => x.path);
          return;
        }
        if (rest.kind === "stuck") {
          const entry = s.plan?.[s.index];
          throw new Error(`stuck: case "${entry?.name}" step ${s.step} can never run`);
        }
        s.step += 1;
        (w.hosts as any)[host].send(rest);
        return;
      }
      if ("env" in action) {
        w.env.advance(action.env.by.ms);
      }
    },
    reply(w, sent, value: any) {
      const a = sent.action as any;
      if (!a || !a.kind) return;
      const s = w.state as State;
      if (a.kind === "eval") {
        if (value && typeof value === "object" && "value" in value) s.obs[a.key] = value.value;
        return;
      }
      if (a.kind === "probe") {
        if (value && typeof value === "object" && "value" in value) {
          s.obs[a.key] = value.value;
          const entry = s.plan?.[s.index];
          const probe = entry ? byName(cases, entry.name).probes?.[a.key] : undefined;
          probe?.(value.value, s);
        }
        return;
      }
      expect(value && value.error ? { error: value.error } : {}, `${a.kind}:${a.sel ?? a.key ?? a.url ?? a.msg ?? ""}`).toEqual({});
      if (a.kind === "goto") expect(value, "goto").toEqual({ navigated: a.url });
      if (a.kind === "click" && !a.optional) expect(value, `click ${a.sel}`).toEqual({ clicked: true });
      if (a.kind === "fill" && !a.optional) expect(value, `fill ${a.sel}`).toEqual({ filled: true });
      if (a.kind === "upload") expect(value, "upload").toEqual({ uploaded: true });
      if (a.kind === "wait" && !a.optional) expect(value, `wait ${a.sel}`).toEqual({ found: true });
      if (a.kind === "waitFor") expect(value, "waitFor").toEqual({ ok: true });
      if (a.kind === "waitGone") expect(value, "waitGone").toEqual({ gone: true });
    },
    check(w) {
      const s = w.state as State;
      if (!s.plan) return;
      const entry = s.plan[s.index];
      if (!entry) return;
      const c = byName(cases, entry.name);
      if (s.step < c.steps.length) return;
      if (w.calls.length > 0) return;
      const snap = (w.snapshots as any)[entry.host];
      c.assert(snap, s.obs, s, entry.host);
    },
  });
}
