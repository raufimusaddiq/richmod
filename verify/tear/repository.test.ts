import { expect } from "bun:test";
import { gen, property } from "@anomaly/tear/pbt";
import { propTest } from "@anomaly/tear/pbt/bun";
import { mkdirSync, mkdtempSync, rmSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { dirname, join } from "node:path";
import { scanComments } from "../../scripts/check-comments.mjs";
import * as checks from "../../scripts/check-repo-invariants.mjs";

function repo(files: Record<string, string>, verify: (root: string) => void) {
  const root = mkdtempSync(join(tmpdir(), "richmod-policy-"));
  try {
    for (const [name, content] of Object.entries(files)) {
      const path = join(root, name);
      mkdirSync(dirname(path), { recursive: true });
      writeFileSync(path, content);
    }
    verify(root);
  } finally {
    rmSync(root, { recursive: true, force: true });
  }
}

const padding = gen.int({ min: 0, max: 6 }).map(n => "\n".repeat(n));
const whitespace = gen.constantFrom(" ", "\n  ", "\t");
const flag = gen.constantFrom(false, true);
const literals = {
  go: ['var s = "//"', "var s = `/* raw */`", "var r = '/'", "//go:build linux\n", "//go:embed assets\n", "//nolint:errcheck\n", "func ExampleX() {\n// Output:\n// 1\n// 2\n}\n"],
  js: ["const r = /\\/\\//g;", "const s = `x ${1} // literal`;", "const el = <p>hi</p>;", "// eslint-disable-next-line no-unused-vars\n"],
  css: [".a{background:url(http://example.org/a)}"],
  sql: ["SELECT '--';", "-- +goose Up\n"],
  sh: ['echo "a # b" ${#x} a#b'],
  yml: ['url: "https://example.org/#x"'],
};

propTest("only real comments have locations, regardless of adjacent syntax", property(
  padding, gen.int({ min: 0, max: 20 }), flag, flag,
  (pad, index, ownLine, block) => {
    for (const [lang, parts] of Object.entries(literals)) {
      const prefix = (lang === "sh" ? "#!/usr/bin/env sh\n" : "") + pad + parts[index % parts.length] + (ownLine ? "\n" : " ");
      const note = ["sh", "yml"].includes(lang) ? "# note" : lang === "css" || block ? "/* note */" : lang === "sql" ? "-- note" : "// note";
      for (const ext of lang === "js" ? ["js", "ts", "tsx"] : [lang]) {
        const actual = scanComments(`x.${ext}`, `${prefix}${note}\n`);
        const lines = prefix.split("\n");
        expect(actual.map(c => [c.text, c.line, c.trailing]), ext).toEqual([[note, lines.length, !!lines.at(-1)?.trim()]]);
      }
    }
    const jsx = `const x = <p>{/* ${index} */}</p>;\nconst y = \`a \${x // expr\n} // literal\`;`;
    expect(scanComments("a.tsx", jsx).map(c => c.text)).toEqual([`/* ${index} */`, "// expr"]);
  }
));

propTest("Bun version agreement depends on every active pin", property(
  gen.int({ min: 0, max: 9 }), gen.int({ min: 0, max: 15 }),
  (patch, mask) => {
    const version = (bit: number) => `1.4.${patch + Number(Boolean(mask & bit))}`;
    repo({
      "apps/web/.bun-version": version(1),
      "apps/web/package.json": JSON.stringify({ packageManager: `bun@${version(2)}` }),
      "verify/tear/package.json": JSON.stringify({ packageManager: `bun@${version(4)}` }),
      "infra/docker/api.Dockerfile": `FROM oven/bun:${version(8)}-alpine`,
    }, root => expect(checks.checkBunVersionParity(root)).toHaveLength(mask === 0 || mask === 15 ? 0 : 1));
  }
));

propTest("financial SQL rules follow statements across line breaks and ignore literals, comments and test files", property(
  padding, whitespace, gen.constantFrom("transaction", "transaction_evidence", "source_event", "audit_log", "document", "salary_event"),
  gen.constantFrom("DOUBLE PRECISION", "FLOAT", "REAL", "NUMERIC(20,0)"), flag,
  (pad, space, table, amount, bare) => {
    const deletion = `DELETE${space}FROM ${table}`;
    const line = pad.length + 1;
    repo({
      "db/migrations/a.sql": `${pad}${deletion};\n-- DELETE FROM audit_log FLOAT TIMESTAMP\nCREATE TABLE t (a ${amount}, b ${bare ? "TIMESTAMP" : "TIMESTAMPTZ"} DEFAULT clock_timestamp(), c TIMESTAMP WITH TIME ZONE, d TEXT DEFAULT 'TIMESTAMP');`,
      "apps/api/a.go": `${pad}const q = \`${deletion}\``,
      "apps/api/a_test.go": deletion,
      "apps/web/app/a.js": `${pad}const q = \`${deletion}\``,
    }, root => {
      const locations = checks.checkNoCanonicalHardDeletes(root).map(s => s.split(" ")[0]).sort();
      expect(locations).toEqual([`apps/api/a.go:${line}`, `apps/web/app/a.js:${line}`, `db/migrations/a.sql:${line}`]);
      const types = checks.checkMigrationTypes(root);
      expect(types).toHaveLength(Number(bare) + Number(amount !== "NUMERIC(20,0)"));
      expect(types.some(s => s.includes("bare TIMESTAMP"))).toBe(bare);
    });
  }
));

propTest("production boundaries distinguish test fixtures, allowed services and forbidden dependencies", property(
  padding, gen.constantFrom("api.openai.com", "api.mistral.ai", "myres.openai.azure.com", "gateway.example.org"),
  gen.constantFrom("py", "java", "js"), flag, flag,
  (pad, hostname, ext, next, redis) => {
    const url = `${pad}https://${hostname}/v1`;
    repo({
      [`scripts/tool.${ext}`]: "",
      "apps/web/package.json": JSON.stringify({ dependencies: next ? { next: "15" } : {} }),
      "apps/worker/client.go": url,
      "apps/worker/client_test.go": url,
      "infra/proxy/conf": url,
      "compose.yaml": `${url}\nimage: ${redis ? "redis:7" : "postgres:18"}`,
    }, root => {
      expect(checks.checkStackBoundaries(root)).toHaveLength(Number(ext !== "js") + Number(next) + Number(redis));
      expect(checks.checkLiteRouterOnly(root).map(s => s.split(" ")[0]).sort()).toEqual(
        hostname === "gateway.example.org" ? [] : ["apps/worker/client.go", "compose.yaml", "infra/proxy/conf"].map(f => `${f}:${pad.length + 1}`)
      );
    });
  }
));

propTest("web and Telegram guardrails distinguish permitted variants from violations", property(
  padding, whitespace, flag, flag, flag, flag,
  (pad, space, english, role, safe, banned) => {
    const msg = `${pad}t.Format(${space}"${english ? "02 Jan 2006" : "02 15:04"}")`;
    repo({
      "apps/worker/internal/telegram/msg.go": msg,
      "apps/worker/internal/telegram/msg_test.go": msg,
      "apps/worker/internal/telegram/month.go": 'var months = []string{"Januari", "Agustus"}',
      "apps/web/app/analytics/page.js": "window.confirm('ok')",
      "apps/web/app/inbox/page.js": `${pad}window.confirm('${banned ? "Review Inbox" : "Kotak Tinjauan"}');\nconst n = Number.${safe ? "isSafeInteger" : "isInteger"}(x) ? BigInt(x) : null;\nconst status = <span${space}${role ? 'role="status" ' : ''}aria-label="status">x</span>;`,
    }, root => {
      expect(checks.checkTelegramDateFormatting(root)).toHaveLength(1 + Number(english));
      expect(checks.checkWebDialogsAndCopy(root)).toHaveLength(1 + Number(banned));
      expect(checks.checkWebSafeIntegerBigInt(root)).toHaveLength(Number(!safe));
      expect(checks.checkWebAriaSpan(root)).toHaveLength(Number(!role));
    });
  }
));
