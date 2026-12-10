import { choice, expect, generated, g, host, test, assert, type Choice } from "@anomaly/tear/mbt";
import { spawnSync } from "node:child_process";
import { resolve } from "node:path";

const ROOT = resolve(import.meta.dir, "../../..");

type Mode = "local" | "prod";

interface ComposeRecord {
  mode: Mode;
  exitCode: number;
  out: string;
  err: string;
  apiNetworks: string[] | null;
  networkInternal: Record<string, boolean | null>;
  replicas: number | null;
}

interface Snap {
  runs: ComposeRecord[];
}

interface App {
  runs: ComposeRecord[];
}

type Action = { kind: "render"; mode: Mode } | { kind: "reRender" };

function composeEnv(): Record<string, string> {
  return {
    ...process.env,
    POSTGRES_DB: "test",
    POSTGRES_USER: "test",
    POSTGRES_PASSWORD: "test",
    DATABASE_URL: "postgres://test:test@db:5432/test?sslmode=disable",
    OSS_ENDPOINT: "https://oss.example.test",
    OSS_BUCKET: "test",
    OSS_ACCESS_KEY: "test",
    OSS_SECRET_KEY: "test",
    OSS_REGION: "ap-southeast-1",
  };
}

function render(mode: Mode): ComposeRecord {
  const files = mode === "prod" ? [join("compose.yaml"), join("compose.production.yaml")] : [join("compose.yaml")];
  const args: string[] = [];
  for (const file of files) args.push("-f", resolve(ROOT, file));
  args.push("config", "--format", "json");
  const result = spawnSync("docker", ["compose", ...args], { env: composeEnv(), encoding: "utf8", timeout: 30000 });
  const out = result.stdout ?? "";
  const err = result.stderr ?? "";
  let parsed: Record<string, unknown> | null = null;
  try {
    parsed = JSON.parse(out) as Record<string, unknown>;
  } catch {
    parsed = null;
  }
  let apiNetworks: string[] | null = null;
  let networkInternal: Record<string, boolean | null> = {};
  let replicas: number | null = null;
  if (parsed !== null) {
    const services = parsed["services"] as Record<string, Record<string, unknown>> | undefined;
    const api = services?.["api"];
    const networks = api?.["networks"] as Record<string, unknown> | string[] | undefined;
    if (Array.isArray(networks)) apiNetworks = [...networks];
    else if (networks !== undefined) apiNetworks = Object.keys(networks);
    const all = parsed["networks"] as Record<string, Record<string, unknown>> | undefined;
    networkInternal = Object.fromEntries(
      Object.entries(all ?? {}).map(([name, network]) => [name, typeof network["internal"] === "boolean" ? (network["internal"] as boolean) : null]),
    );
    const deploy = api?.["deploy"] as Record<string, unknown> | undefined;
    replicas = typeof deploy?.["replicas"] === "number" ? (deploy["replicas"] as number) : null;
  }
  return {
    mode,
    exitCode: result.status ?? -1,
    out,
    err,
    apiNetworks,
    networkInternal,
    replicas,
  };
}

function join(...parts: string[]): string {
  return parts.join("/");
}

const composeHost = host<App, Action, ComposeRecord, Snap>({
  open: () => ({ runs: [] }),
  act: (app, action) => {
    const record = action.kind === "render" ? render(action.mode) : render("local");
    app.runs.push(record);
    return record;
  },
  observe: (app) => ({
    runs: app.runs.map((record) => ({
      mode: record.mode,
      exitCode: record.exitCode,
      out: record.out.slice(0, 200),
      err: record.err,
      apiNetworks: record.apiNetworks,
      networkInternal: record.networkInternal,
      replicas: record.replicas,
    })),
  }),
});

interface State {
  seq: number;
}

export default test<Action, State>({
  id: "infra-compose",
  description: "compose config keeps the api off public networks and at one replica in production",
  maxSteps: 4,
  hosts: { compose: composeHost },
  state: () => ({ seq: 0 }),
  choices: (w): Choice<Action>[] => {
    const out: Choice<Action>[] = [
      choice({ kind: "render", mode: "local" }),
      choice({ kind: "render", mode: "prod" }),
      generated("render-mode", g.object({ kind: g.constant("render"), mode: g.element(["local", "prod"] as const) })),
      choice({ kind: "reRender" }),
    ];
    return out;
  },
  act(w, action) {
    w.hosts.compose.send(action);
  },
  reply(w, sent, value) {
    const r = value as ComposeRecord;
    const n = ++w.state.seq;
    expect(r.exitCode, `run${n}-exit`).toEqual(0);
    assert(r.apiNetworks !== null && r.apiNetworks.length > 0, `run${n}-api-networks`, "api must be on at least one network");
    assert(
      (r.apiNetworks ?? []).some((name) => r.networkInternal[name] !== true),
      `run${n}-some-non-internal`,
      "api must be reachable on a non-internal network",
    );
    if (r.mode === "local") {
      expect(r.networkInternal["internal"], `run${n}-internal-network`).toEqual(true);
    }
    if (r.mode === "prod") {
      expect(r.replicas, `run${n}-replicas`).toEqual(1);
    }
  },
  check(w) {
    const snap = w.snapshots.compose;
    expect(snap.runs.length, "runs-count").toEqual(w.state.seq);
    const local = snap.runs.filter((record) => record.mode === "local");
    if (local.length > 0) {
      const first = local[0]!.apiNetworks;
      for (const [index, record] of local.entries()) {
        expect(JSON.stringify(record.apiNetworks), `local-networks-stable-${index}`).toEqual(JSON.stringify(first));
      }
    }
  },
});
