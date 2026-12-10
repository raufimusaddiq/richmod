import assert from "node:assert/strict";
import { mkdirSync, mkdtempSync, rmSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { dirname, join, resolve } from "node:path";
import test from "node:test";
import { fileURLToPath } from "node:url";
import {
  checkBunVersionParity,
  checkLiteRouterOnly,
  checkMigrationTypes,
  checkNoCanonicalHardDeletes,
  checkStackBoundaries,
  checkTelegramDateFormatting,
  checkWebAriaSpan,
  checkWebDialogsAndCopy,
  checkWebSafeIntegerBigInt,
  runAllChecks,
} from "./check-repo-invariants.mjs";

const repoRoot = resolve(fileURLToPath(new URL("..", import.meta.url)));

function withTempRepo(files, fn) {
  const dir = mkdtempSync(join(tmpdir(), "richmod-invariants-"));
  try {
    for (const [rel, content] of Object.entries(files)) {
      const full = join(dir, rel);
      mkdirSync(dirname(full), { recursive: true });
      writeFileSync(full, content);
    }
    return fn(dir);
  } finally {
    rmSync(dir, { recursive: true, force: true });
  }
}

test("current repository satisfies all invariant checks", () => {
  assert.deepEqual(runAllChecks(repoRoot), []);
});

test("checkBunVersionParity catches version drift across the four pinned files", () => {
  const base = {
    "apps/web/.bun-version": "1.4.4\n",
    "apps/web/package.json": JSON.stringify({ packageManager: "bun@1.4.4" }),
    "verify/tear/package.json": JSON.stringify({ packageManager: "bun@1.4.4" }),
    ".github/workflows/ci.yml": "bun-version: 1.4.4\n",
    "infra/docker/api.Dockerfile": "FROM oven/bun:1.4.4-alpine AS web\n",
  };
  withTempRepo(base, (dir) => assert.deepEqual(checkBunVersionParity(dir), []));
  withTempRepo({ ...base, "apps/web/.bun-version": "1.4.5\n" }, (dir) => {
    const errors = checkBunVersionParity(dir);
    assert.equal(errors.length, 1);
    assert.match(errors[0], /Bun version mismatch/);
  });
  withTempRepo({ ...base, "verify/tear/package.json": JSON.stringify({ packageManager: "bun@1.4.3" }) }, (dir) => {
    const errors = checkBunVersionParity(dir);
    assert.equal(errors.length, 1);
    assert.match(errors[0], /Bun version mismatch/);
    assert.match(errors[0], /verify\/tear\/package\.json=bun@|verify\/tear\/package\.json=1\.4\.3/);
  });
});

test("checkStackBoundaries rejects python, next.js, and forbidden infra dependencies", () => {
  withTempRepo(
    {
      "scripts/helper.py": "print(1)\n",
      "apps/web/package.json": JSON.stringify({ dependencies: { next: "15.0.0" } }),
      "compose.yaml": "services:\n  cache:\n    image: redis:7\n",
    },
    (dir) => {
      const errors = checkStackBoundaries(dir);
      assert.equal(errors.length, 3);
    },
  );
});

test("checkLiteRouterOnly rejects direct upstream LLM hosts and SDK imports across apps, infra, and compose", () => {
  withTempRepo(
    {
      "apps/worker/client.go": 'package worker\nconst url = "https://api.openai.com/v1/responses"\n',
      "apps/worker/client_test.go": 'package worker\nconst url = "https://api.openai.com/v1/responses"\n',
      "compose.yaml": 'services:\n  worker:\n    environment:\n      LLM_GATEWAY_BASE_URL: https://api.mistral.ai/v1\n',
      "infra/proxy/conf": "proxy_pass https://myres.openai.azure.com;\n",
    },
    (dir) => {
      const errors = checkLiteRouterOnly(dir).sort();
      assert.equal(errors.length, 3);
      assert.match(errors[0], /client\.go:2/);
      assert.match(errors[1], /compose\.yaml:4/);
      assert.match(errors[2], /infra\/proxy\/conf:1/);
    },
  );
});

test("checkMigrationTypes rejects float types and bare TIMESTAMP while allowing TIMESTAMPTZ and clock_timestamp", () => {
  withTempRepo(
    {
      "db/migrations/0001_ok.sql": "-- FLOAT TIMESTAMP\nCREATE TABLE t (a NUMERIC(20,0), b TIMESTAMPTZ DEFAULT clock_timestamp(), c TIMESTAMP WITH TIME ZONE, note TEXT DEFAULT 'TIMESTAMP');\n",
      "db/migrations/0002_bad.sql": "CREATE TABLE bad (amt DOUBLE PRECISION, ts TIMESTAMP NOT NULL);\n",
    },
    (dir) => {
      const errors = checkMigrationTypes(dir);
      assert.equal(errors.length, 2);
      assert.match(errors[0], /DOUBLE PRECISION/);
      assert.match(errors[1], /bare TIMESTAMP/);
    },
  );
});

test("checkNoCanonicalHardDeletes rejects single-line, multi-line, and SQL migration DELETE FROM canonical tables", () => {
  withTempRepo(
    {
      "apps/api/delete.go": 'package api\nconst q = "DELETE FROM transaction WHERE id = $1"\nconst m = `DELETE\n  FROM source_event WHERE id = $1`\n',
      "apps/api/delete_test.go": 'package api\nconst q = "DELETE FROM transaction WHERE id = $1"\n',
      "db/migrations/0099_bad.sql": "-- DELETE FROM transaction\nDELETE FROM audit_log WHERE id = $1;\n",
      "apps/web/app/bad.js": 'export const sql = "DELETE FROM document";\n',
    },
    (dir) => {
      const errors = checkNoCanonicalHardDeletes(dir).sort();
      assert.equal(errors.length, 4);
      assert.match(errors[0], /delete\.go:2/);
      assert.match(errors[1], /delete\.go:3/);
      assert.match(errors[2], /bad\.js:1/);
      assert.match(errors[3], /0099_bad\.sql:2/);
    },
  );
});

test("checkTelegramDateFormatting rejects English layouts (single/multiline) and bespoke full-month tables in non-test Telegram Go", () => {
  withTempRepo(
    {
      "apps/worker/internal/telegram/msg.go": 'package telegram\nfunc f(t time.Time) string { return t.Format("02 Jan 2006") }\n',
      "apps/worker/internal/telegram/multi.go": 'package telegram\nfunc f(t time.Time) string { return t.Format(\n"02 Jan 2006") }\n',
      "apps/worker/internal/telegram/full.go": 'package telegram\nvar m = []string{"Januari", "Agustus"}\n',
      "apps/worker/internal/telegram/ok.go": 'package telegram\nfunc f(t time.Time) string { return t.Format("02 15:04") }\n',
    },
    (dir) => {
      const errors = checkTelegramDateFormatting(dir).sort();
      assert.equal(errors.length, 3);
      assert.match(errors[0], /full\.go:2/);
      assert.match(errors[1], /msg\.go:2/);
      assert.match(errors[2], /multi\.go:2/);
    },
  );
});

test("checkWebDialogsAndCopy enforces useDialogs and Indonesian domain vocabulary", () => {
  withTempRepo(
    {
      "apps/web/app/analytics/page.js": 'export function guard() { return window.confirm("ok?"); }\n',
      "apps/web/app/inbox/page.js": 'export const title = "Review Inbox"; export function ask() { return window.confirm("sure?"); }\n',
    },
    (dir) => {
      const errors = checkWebDialogsAndCopy(dir);
      assert.equal(errors.length, 2);
      assert.match(errors[0], /window\.confirm/);
      assert.match(errors[1], /Review Inbox/);
    },
  );
});

test("checkWebSafeIntegerBigInt rejects Number.isInteger in files that convert to BigInt", () => {
  withTempRepo(
    {
      "apps/web/app/lib/bad.js": "export const f = v => (Number.isInteger(v) ? BigInt(v) : null);\n",
      "apps/web/app/lib/ok.js": "export const f = v => (Number.isSafeInteger(v) ? BigInt(v) : null);\n",
    },
    (dir) => {
      const errors = checkWebSafeIntegerBigInt(dir);
      assert.equal(errors.length, 1);
      assert.match(errors[0], /bad\.js:1/);
    },
  );
});

test("checkWebAriaSpan rejects single-line and multi-line roleless span elements with aria-label", () => {
  withTempRepo(
    {
      "apps/web/app/components/Bad.js": 'export const Bad = () => <span aria-label="status">x</span>;\nexport const Multi = () => <span\n  aria-label="status">x</span>;\n',
      "apps/web/app/components/Ok.js": 'export const Ok = () => <span role="status" aria-label="status">x</span>;\n',
    },
    (dir) => {
      const errors = checkWebAriaSpan(dir);
      assert.equal(errors.length, 2);
      assert.match(errors[0], /Bad\.js:1/);
      assert.match(errors[1], /Bad\.js:2/);
    },
  );
});
