import { choice, expect, generated, g, host, test, assert, type Choice } from "@anomaly/tear/mbt";
import { spawn, spawnSync, type ChildProcess } from "node:child_process";
import { chmodSync, existsSync, mkdirSync, mkdtempSync, readFileSync, rmSync, symlinkSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join, resolve } from "node:path";

const ROOT = resolve(import.meta.dir, "../../..");
const SCRIPT = join(ROOT, "infra/backup/backup.sh");

type Repo = "existing" | "missing" | "broken";

interface ProbeCase {
  repo: Repo;
  msg: string;
  code: number;
}

const CASES: ProbeCase[] = [
  { repo: "existing", msg: "", code: 0 },
  { repo: "missing", msg: "Fatal: unable to open config file: Stat: file does not exist", code: 10 },
  { repo: "missing", msg: "Fatal: unable to open repository: Is there a repository at the specified location?", code: 1 },
  { repo: "missing", msg: "Fatal: open config: no such file or directory", code: 1 },
  { repo: "missing", msg: "Fatal: S3 error: NoSuchKey: The specified key does not exist.", code: 1 },
  { repo: "missing", msg: "Fatal: S3 error: NoSuchBucket: The specified bucket does not exist", code: 1 },
  { repo: "broken", msg: "Fatal: unable to open repository: dial tcp: i/o timeout", code: 1 },
  { repo: "broken", msg: "Fatal: repository lock is already held by unknown process", code: 1 },
  { repo: "broken", msg: "Fatal: config file has invalid password", code: 1 },
  { repo: "broken", msg: "Fatal: unable to open config file: Stat: Does Not Exist", code: 1 },
];

type Action =
  | { kind: "run"; probe: ProbeCase; tag: string }
  | { kind: "holdLock" }
  | { kind: "releaseLock" }
  | { kind: "plantForeign" }
  | { kind: "symlinkStaging" }
  | { kind: "plantDump"; content: string };

interface RunRecord {
  repo: Repo;
  msg: string;
  tag: string;
  exitCode: number;
  out: string;
  log: string[];
  backupArgs: string | null;
  forgetArgs: string | null;
  dumpBefore: string | null;
  dumpAfter: string | null;
  stagingDumpAfter: string | null;
  foreignBefore: boolean;
  foreignAfter: boolean;
}

interface Snap {
  runs: RunRecord[];
  held: boolean;
  symlinked: boolean;
  foreign: boolean;
}

interface App {
  work: string;
  tmp: string;
  bin: string;
  pw: string;
  log: string;
  args: string;
  runs: RunRecord[];
  held: boolean;
  symlinked: boolean;
  foreign: boolean;
  holder: ChildProcess | null;
}

const RESTIC_STUB = `#!/bin/sh
printf '%s\\n' "$1" >> "$STUB_LOG"
printf '%s\\n' "$*" >> "$STUB_ARGS"
if [ "$1" = unlock ]; then
  if [ "$STUB_MODE" = broken ]; then exit 1; fi
  exit 0
fi
if [ "$1" = cat ]; then
  if [ "$STUB_MODE" = existing ]; then exit 0; fi
  printf '%s\\n' "$STUB_MSG" >&2
  exit "$STUB_CODE"
fi
exit 0
`;

const PG_DUMP_STUB = [
  "#!/bin/sh",
  'for a in "$@"; do',
  '  case "$a" in',
  `    --file=*) printf 'dump:%s' "$RUN_TAG" > "\${a#--file=}" ;;`,
  "  esac",
  "done",
  "",
].join("\n");

const PG_RESTORE_STUB = [
  "#!/bin/sh",
  'for a in "$@"; do',
  '  case "$a" in',
  `    --list) [ -f "$2" ] && cp "$2" "$DUMP_COPY" || true ;;`,
  "  esac",
  "done",
  "exit 0",
  "",
].join("\n");

function readOrNull(path: string): string | null {
  try {
    return readFileSync(path, "utf8");
  } catch {
    return null;
  }
}

function linesOf(path: string): string[] {
  const text = readOrNull(path);
  return text === null ? [] : text.split("\n").filter((line) => line.length > 0);
}

const backupHost = host<App, Action, RunRecord | Snap, Snap>({
  open: () => {
    const work = mkdtempSync(join(tmpdir(), "tear-backup-"));
    const bin = join(work, "bin");
    const tmp = join(work, "tmp");
    mkdirSync(bin, { recursive: true });
    mkdirSync(tmp, { recursive: true });
    const pw = join(work, "pw");
    writeFileSync(pw, "pw\n");
    writeFileSync(join(bin, "restic"), RESTIC_STUB);
    writeFileSync(join(bin, "pg_dump"), PG_DUMP_STUB);
    writeFileSync(join(bin, "pg_restore"), PG_RESTORE_STUB);
    chmodSync(join(bin, "restic"), 0o755);
    chmodSync(join(bin, "pg_dump"), 0o755);
    chmodSync(join(bin, "pg_restore"), 0o755);
    return {
      work,
      tmp,
      bin,
      pw,
      log: join(work, "log"),
      args: join(work, "log.args"),
      runs: [],
      held: false,
      symlinked: false,
      foreign: false,
      holder: null,
    };
  },
  act: async (app, action) => {
    const staging = join(app.tmp, "family-finance-backup");
    if (action.kind === "run") {
      const dumpBefore = readOrNull(join(staging, "database.dump"));
      const foreignBefore = existsSync(join(staging, "unrelated"));
      writeFileSync(app.log, "");
      writeFileSync(app.args, "");
      const env = {
        ...process.env,
        PATH: `${app.bin}:${process.env["PATH"] ?? ""}`,
        TMPDIR: app.tmp,
        STUB_LOG: app.log,
        STUB_ARGS: app.args,
        STUB_MODE: action.probe.repo,
        STUB_MSG: action.probe.msg,
        STUB_CODE: String(action.probe.code),
        RUN_TAG: action.tag,
        DUMP_COPY: join(app.work, "dumpcopy"),
        DATABASE_URL: "postgres://stub",
        RESTIC_REPOSITORY: "s3:stub",
        RESTIC_PASSWORD_FILE: app.pw,
      };
      rmSync(join(app.work, "dumpcopy"), { force: true });
      const r = spawnSync("sh", [SCRIPT], { env, encoding: "utf8", timeout: 20000 });
      const argLines = linesOf(app.args);
      const record: RunRecord = {
        repo: action.probe.repo,
        msg: action.probe.msg,
        tag: action.tag,
        exitCode: r.status ?? -1,
        out: `${r.stdout ?? ""}${r.stderr ?? ""}`,
        log: linesOf(app.log),
        backupArgs: argLines.find((line) => line.startsWith("backup ")) ?? null,
        forgetArgs: argLines.find((line) => line.startsWith("forget ")) ?? null,
        dumpBefore,
        dumpAfter: readOrNull(join(app.work, "dumpcopy")),
        stagingDumpAfter: readOrNull(join(staging, "database.dump")),
        foreignBefore,
        foreignAfter: existsSync(join(staging, "unrelated")),
      };
      app.runs.push(record);
      return record;
    }
    if (action.kind === "holdLock") {
      app.holder = spawn("flock", [join(app.tmp, "family-finance-backup.lock"), "sleep", "30"], { stdio: "ignore" });
      await new Promise((resolveSleep) => setTimeout(resolveSleep, 300));
      app.held = true;
      return { runs: app.runs, held: app.held, symlinked: app.symlinked, foreign: app.foreign };
    }
    if (action.kind === "releaseLock") {
      const holder = app.holder;
      if (holder !== null) {
        const exited = new Promise((resolveExit) => holder.once("exit", resolveExit));
        holder.kill("SIGTERM");
        await exited;
      }
      app.holder = null;
      app.held = false;
      return { runs: app.runs, held: app.held, symlinked: app.symlinked, foreign: app.foreign };
    }
    if (action.kind === "plantForeign") {
      mkdirSync(staging, { recursive: true });
      writeFileSync(join(staging, "unrelated"), "foreign-content");
      app.foreign = true;
      return { runs: app.runs, held: app.held, symlinked: app.symlinked, foreign: app.foreign };
    }
    if (action.kind === "symlinkStaging") {
      rmSync(staging, { recursive: true, force: true });
      const elsewhere = join(app.work, "elsewhere");
      mkdirSync(elsewhere, { recursive: true });
      symlinkSync(elsewhere, staging);
      app.symlinked = true;
      app.foreign = false;
      return { runs: app.runs, held: app.held, symlinked: app.symlinked, foreign: app.foreign };
    }
    mkdirSync(staging, { recursive: true });
    writeFileSync(join(staging, "database.dump"), action.content);
    return { runs: app.runs, held: app.held, symlinked: app.symlinked, foreign: app.foreign };
  },
  observe: (app) => ({
    runs: app.runs.map((record) => ({ ...record, log: [...record.log] })),
    held: app.held,
    symlinked: app.symlinked,
    foreign: app.foreign,
  }),
  close: (app) => {
    if (app.holder !== null && !app.holder.killed) app.holder.kill("SIGTERM");
    rmSync(app.work, { recursive: true, force: true });
  },
});

interface State {
  seq: number;
}

export default test<Action, State>({
  id: "infra-backup",
  description: "backup.sh against stubbed restic, pg_dump and pg_restore",
  maxSteps: 9,
  hosts: { backup: backupHost },
  state: () => ({ seq: 0 }),
  choices: (w): Choice<Action>[] => {
    const app = w.apps.backup;
    const out: Choice<Action>[] = [
      generated(
        "run",
        g.object({
          kind: g.constant("run"),
          probe: g.element(CASES),
          tag: g.string({ charset: "alphanumeric", minLen: 1, maxLen: 5 }),
        }),
        3,
      ),
      choice({ kind: "run", probe: CASES[0]!, tag: "orig" }),
      choice({ kind: "run", probe: CASES[1]!, tag: "orig" }),
      choice({ kind: "run", probe: CASES[6]!, tag: "orig" }),
    ];
    if (app.held) {
      out.push(choice({ kind: "releaseLock" }, 2));
    } else {
      out.push(choice({ kind: "holdLock" }));
    }
    if (!app.symlinked) {
      if (!app.foreign) out.push(choice({ kind: "plantForeign" }));
      out.push(
        generated(
          "plant-dump",
          g.object({
            kind: g.constant("plantDump"),
            content: g.string({ charset: "alphanumeric", minLen: 1, maxLen: 6 }),
          }),
        ),
      );
      out.push(choice({ kind: "symlinkStaging" }));
    }
    return out;
  },
  act(w, action) {
    w.hosts.backup.send(action);
  },
  reply(w, sent, value) {
    const action = sent.action as Action;
    if (action.kind !== "run") return;
    const r = value as RunRecord;
    const n = ++w.state.seq;
    if (r.out.includes("holds")) {
      assert(r.exitCode !== 0, `run${n}-lock-refused`, `a concurrent run must refuse, exited ${r.exitCode}`);
      expect(r.stagingDumpAfter, `run${n}-dump-preserved`).toEqual(r.dumpBefore);
    } else if (r.out.includes("not a plain directory")) {
      assert(r.exitCode !== 0, `run${n}-symlink-refused`, `a symlinked staging path must be refused, exited ${r.exitCode}`);
    } else if (r.repo === "broken") {
      assert(r.exitCode !== 0, `run${n}-broken-fails`, `broken repository access must fail, exited ${r.exitCode}`);
      assert(!r.log.includes("init"), `run${n}-broken-no-init`, "broken repository access must not run init");
      assert(r.out.includes(r.msg), `run${n}-broken-error-shown`, "the real restic error must be shown");
      expect(r.log[0], `run${n}-unlock-first`).toEqual("unlock");
    } else {
      expect(r.exitCode, `run${n}-exit`).toEqual(0);
      if (r.repo === "missing") {
        assert(r.log.includes("init"), `run${n}-missing-init`, "missing repository should be initialised");
        assert(
          r.log.indexOf("init") < r.log.indexOf("backup"),
          `run${n}-init-before-backup`,
          "the repository must be initialised before the backup",
        );
      } else {
        assert(!r.log.includes("init"), `run${n}-existing-no-init`, "existing repository must not be re-initialised");
      }
      assert(r.log.includes("backup"), `run${n}-backup-ran`, "the backup must run");
      expect(r.log[0], `run${n}-unlock-first`).toEqual("unlock");
      expect(
        r.log.filter((line) => line === "backup" || line === "check" || line === "forget"),
        `run${n}-order`,
      ).toEqual(["backup", "check", "forget"]);
      assert(
        r.backupArgs !== null && r.backupArgs.includes("--host family-finance"),
        `run${n}-host-pinned`,
        "backup must pin its host",
      );
      assert(
        r.forgetArgs !== null && r.forgetArgs.includes("--group-by tags"),
        `run${n}-forget-group-by`,
        "forget must group by tags",
      );
      expect(r.dumpAfter, `run${n}-dump-content`).toEqual(`dump:${r.tag}`);
    }
    if (r.foreignBefore) {
      assert(r.foreignAfter, `run${n}-foreign-preserved`, "foreign files in the staging dir must not be deleted");
    }
  },
  check(w) {
    const snap = w.snapshots.backup;
    expect(snap.runs.length, "runs-count").toEqual(w.state.seq);
    const succeeded = snap.runs.filter((record) => record.exitCode === 0);
    if (succeeded.length > 0) {
      const first = succeeded[0]!.backupArgs;
      for (const [index, record] of succeeded.entries()) {
        expect(record.backupArgs, `backup-args-stable-${index}`).toEqual(first);
      }
    }
    for (const [index, record] of snap.runs.entries()) {
      if (record.foreignBefore) {
        assert(record.foreignAfter, `foreign-preserved-${index}`, "foreign files in the staging dir must not be deleted");
      }
    }
  },
});
