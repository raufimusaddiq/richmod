import { choice, expect, generated, g, host, test, assert, type Choice } from "@anomaly/tear/mbt";
import { spawnSync } from "node:child_process";
import { chmodSync, existsSync, mkdirSync, mkdtempSync, readFileSync, rmSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join, resolve } from "node:path";

const ROOT = resolve(import.meta.dir, "../../..");
const SCRIPT = join(ROOT, "infra/deploy/post-deploy.sh");
const REGISTRY = "ghcr.io/raufimusaddiq";
const ORIGIN = "https://finance.example.test";

type Mode = "missingEnv" | "fullEnv" | "sameTags";

interface ImageCase {
  repo: string;
  tags: string[];
}

interface RunRecord {
  mode: Mode;
  exitCode: number;
  out: string;
  err: string;
  curlLog: string[];
  rmLog: string[];
  injected: boolean;
  cases: ImageCase[];
}

interface Snap {
  runs: RunRecord[];
}

interface App {
  work: string;
  tmp: string;
  runs: RunRecord[];
}

const CURL_STUB = `#!/bin/sh
printf '%s\\n' "$*" >> "$CURL_LOG"
case "$*" in
  *getWebhookInfo*) printf '%s\\n' "{\\"ok\\":true,\\"result\\":{\\"url\\":\\"$WEBHOOK_URL\\",\\"pending_update_count\\":0}}" ;;
esac
exit 0
`;

const DOCKER_STUB = `#!/bin/sh
case "$*" in
  "image ls "*)
    repository=$3
    case "$repository" in
      *richmod-api) tags=$STUB_API_TAGS ;;
      *richmod-worker) tags=$STUB_WORKER_TAGS ;;
      *richmod-migrate) tags=$STUB_MIGRATE_TAGS ;;
      *) tags="" ;;
    esac
    for tag in $tags; do
      printf '%s:%s\\n' "$repository" "$tag"
    done
    ;;
  "image rm "*) printf '%s\\n' "$3" >> "$RM_LOG" ;;
esac
exit 0
`;

function linesOf(path: string): string[] {
  try {
    return readFileSync(path, "utf8").split("\n").filter((line) => line.length > 0);
  } catch {
    return [];
  }
}

function writeStubs(app: App): void {
  writeFileSync(join(app.tmp, "curl"), CURL_STUB);
  writeFileSync(join(app.tmp, "docker"), DOCKER_STUB);
  chmodSync(join(app.tmp, "curl"), 0o755);
  chmodSync(join(app.tmp, "docker"), 0o755);
}

const postDeployHost = host<App, { kind: "run"; mode: Mode; cases: ImageCase[] }, RunRecord, Snap>({
  open: () => {
    const work = mkdtempSync(join(tmpdir(), "tear-postdeploy-"));
    const tmp = join(work, "tmp");
    mkdirSync(tmp, { recursive: true });
    const app: App = { work, tmp, runs: [] };
    writeStubs(app);
    return app;
  },
  act: (app, action) => {
    const envFile = join(app.tmp, "finance.env");
    const curlLog = join(app.tmp, "curl.log");
    const rmLog = join(app.tmp, "rm.log");
    writeFileSync(curlLog, "");
    writeFileSync(rmLog, "");
    const cases: ImageCase[] = action.cases.map((c) => ({ repo: c.repo, tags: [...c.tags] }));
    const tagsByRepo = new Map(cases.map((c) => [c.repo, c.tags.join(" ")]));
    const webhookUrl = `${ORIGIN}/webhooks/telegram`;
    if (action.mode === "missingEnv") {
      rmSync(envFile, { force: true });
    } else {
      writeFileSync(
        envFile,
        [
          "POSTGRES_PASSWORD=$(touch should-not-run)",
          `WEB_ORIGIN=${ORIGIN}`,
          "TELEGRAM_BOT_TOKEN=123:test-token",
          "TELEGRAM_WEBHOOK_SECRET=test-secret",
          "",
        ].join("\n"),
      );
    }
    const previous = action.mode === "sameTags" ? "sha-current" : "sha-previous";
    const env: Record<string, string> = {
      ...process.env,
      PATH: `${app.tmp}:${process.env["PATH"] ?? ""}`,
      RICHMOD_ENV_FILE: action.mode === "missingEnv" ? join(app.tmp, "missing.env") : envFile,
      CURL_LOG: curlLog,
      RM_LOG: rmLog,
      WEBHOOK_URL: webhookUrl,
      RICHMOD_IMAGE_REGISTRY: REGISTRY,
      RICHMOD_IMAGE_TAG: "sha-current",
      RICHMOD_PREVIOUS_IMAGE_TAG: previous,
      DOCKER_BIN: "docker",
      RICHMOD_HEALTH_URL: "http://health",
      RICHMOD_READY_URL: "http://ready",
      STUB_TAGS: cases.map((c) => c.tags.join(" ")).join("\n"),
      STUB_API_TAGS: tagsByRepo.get("api") ?? "",
      STUB_WORKER_TAGS: tagsByRepo.get("worker") ?? "",
      STUB_MIGRATE_TAGS: tagsByRepo.get("migrate") ?? "",
    };
    delete env["WEB_ORIGIN"];
    delete env["TELEGRAM_BOT_TOKEN"];
    delete env["TELEGRAM_WEBHOOK_SECRET"];
    const result = spawnSync("sh", [SCRIPT], { env, encoding: "utf8", timeout: 20000, cwd: app.tmp });
    const curlLines = linesOf(curlLog);
    const expectedNew = action.mode === "sameTags" ? 0 : cases.flatMap((c) => c.tags).filter((tag) => tag.startsWith("sha-") && tag !== "sha-current" && tag !== "sha-previous").length;
    const record: RunRecord = {
      mode: action.mode,
      exitCode: result.status ?? -1,
      out: result.stdout ?? "",
      err: result.stderr ?? "",
      curlLog: curlLines,
      rmLog: linesOf(rmLog),
      injected: existsSync(join(app.tmp, "should-not-run")),
      cases,
    };
    app.runs.push(record);
    return record;
  },
  observe: (app) => ({ runs: app.runs.map((r) => ({ ...r, curlLog: [...r.curlLog], rmLog: [...r.rmLog] })) }),
  close: (app) => {
    rmSync(app.work, { recursive: true, force: true });
  },
});

interface State {
  seq: number;
}

const ORIG_CASES: ImageCase[] = [
  { repo: "api", tags: ["sha-current", "sha-previous", "sha-old"] },
  { repo: "worker", tags: ["sha-current", "sha-previous", "sha-old"] },
  { repo: "migrate", tags: ["sha-current", "sha-previous", "sha-old"] },
];

const origCase = (mode: Mode): { kind: "run"; mode: Mode; cases: ImageCase[] } => ({
  kind: "run",
  mode,
  cases: ORIG_CASES.map((c) => ({ repo: c.repo, tags: [...c.tags] })),
});

export default test<{ kind: "run"; mode: Mode; cases: ImageCase[] }, State>({
  id: "infra-post-deploy",
  description: "post-deploy.sh warns without telegram env, checks the webhook with it, and keeps current and previous images",
  maxSteps: 5,
  hosts: { "post-deploy": postDeployHost },
  state: () => ({ seq: 0 }),
  choices: (w): Choice<{ kind: "run"; mode: Mode; cases: ImageCase[] }>[] => [
    choice(origCase("missingEnv")),
    choice(origCase("fullEnv")),
    choice(origCase("sameTags")),
    generated(
      "run-mode",
      g.object({
        kind: g.constant("run"),
        mode: g.element(["missingEnv", "fullEnv", "sameTags"] as const),
        cases: g.array(
          g.object({
            repo: g.element(["api", "worker", "migrate"] as const),
            tags: g.array(g.element(["sha-current", "sha-previous", "sha-old", "latest", "sha-newer-auto"] as const), {
              minLen: 1,
              maxLen: 4,
            }),
          }),
          { minLen: 1, maxLen: 3 },
        ),
      }),
    ),
  ],
  act(w, action) {
    w.hosts["post-deploy"].send(action);
  },
  reply(w, sent, value) {
    const r = value as RunRecord;
    const n = ++w.state.seq;
    expect(r.exitCode, `run${n}-exit`).toEqual(0);
    const keep = new Set(["sha-current", "sha-previous"]);
    for (const line of r.rmLog) {
      const tag = line.slice(line.lastIndexOf(":") + 1);
      assert(!keep.has(tag), `run${n}-keeps-current-previous`, `must not remove ${line}`);
      assert(tag.startsWith("sha-"), `run${n}-only-sha-tags`, `must only remove sha-* images, removed ${line}`);
    }
    if (r.mode === "missingEnv") {
      assert(r.err.includes("telegram webhook --check failed"), `run${n}-warns-without-env`, "missing telegram env must warn");
      expect(r.curlLog.length >= 2, `run${n}-health-curls`).toEqual(true);
      const isOrig = r.cases.length === 3 && r.cases.every((c) => c.tags.join(",") === "sha-current,sha-previous,sha-old");
      if (isOrig) {
        expect(r.rmLog.length, `run${n}-orig-rm-count`).toEqual(3);
      }
    } else if (r.mode === "fullEnv") {
      assert(!r.err.includes("telegram webhook --check failed"), `run${n}-no-warn-with-env`, "full env must not warn");
      assert(
        r.out.includes(`telegram webhook ok: ${ORIGIN}/webhooks/telegram`),
        `run${n}-webhook-ok`,
        "the webhook check must report ok",
      );
      assert(r.curlLog.some((line) => line.includes("getWebhookInfo")), `run${n}-get-webhook-info`, "the webhook info must be fetched");
      assert(!r.injected, `run${n}-env-not-executed`, "env file values must not be executed");
    } else {
      assert(r.err.includes("identical; skipping image cleanup"), `run${n}-same-tags-skip`, "identical tags must skip cleanup");
      expect(r.rmLog.length, `run${n}-same-tags-no-rm`).toEqual(0);
    }
  },
  check(w) {
    const snap = w.snapshots["post-deploy"];
    expect(snap.runs.length, "runs-count").toEqual(w.state.seq);
  },
});
