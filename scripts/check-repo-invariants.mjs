import { existsSync, readdirSync, readFileSync, statSync } from "node:fs";
import { basename, extname, join, relative, resolve } from "node:path";
import { fileURLToPath } from "node:url";

const FORBIDDEN_INFRA_TOKENS = [
  "ollama",
  "redis",
  "kafka",
  "rabbitmq",
  "qdrant",
  "milvus",
  "weaviate",
  "chromadb",
];

const CANONICAL_TABLES = [
  "transaction",
  "transaction_evidence",
  "source_event",
  "audit_log",
  "document",
  "salary_event",
];

const BANNED_WEB_COPY = [
  "Wealth Account",
  "Akun Wealth",
  "Review Inbox",
  "lebih hemat",
  "lebih boros",
];

const UPSTREAM_LLM_HOSTS = [
  "api.openai.com",
  "api.anthropic.com",
  "generativelanguage.googleapis.com",
  "api.mistral.ai",
  "api.groq.com",
  "api.deepseek.com",
  "openai.azure.com",
];

const UPSTREAM_LLM_SDKS = [
  "openai-go",
  "anthropic-sdk-go",
  "google.golang.org/genai",
];

function walkFiles(dir, predicate, results = []) {
  if (!existsSync(dir)) return results;
  for (const entry of readdirSync(dir, { withFileTypes: true })) {
    if (
      entry.name === ".git" ||
      entry.name === "node_modules" ||
      entry.name === "out" ||
      entry.name === "vendor"
    ) {
      continue;
    }
    const full = join(dir, entry.name);
    if (entry.isDirectory()) {
      walkFiles(full, predicate, results);
    } else if (entry.isFile() && predicate(full, entry.name)) {
      results.push(full);
    }
  }
  return results;
}

function toPosix(p) {
  return p.replaceAll("\\", "/");
}

function stripSqlCommentsAndStrings(sql) {
  return sql
    .replace(/--[^\n]*/g, "")
    .replace(/\/\*[\s\S]*?\*\//g, "")
    .replace(/'(?:''|[^'])*'/g, "''");
}

export function checkBunVersionParity(root) {
  const errors = [];
  const bunVersionPath = join(root, "apps/web/.bun-version");
  const pkgPath = join(root, "apps/web/package.json");
  const tearPkgPath = join(root, "verify/tear/package.json");
  const ciPath = join(root, ".github/workflows/ci.yml");
  const dockerfilePath = join(root, "infra/docker/api.Dockerfile");

  const pins = [];
  if (!existsSync(bunVersionPath)) {
    errors.push("missing apps/web/.bun-version");
  } else {
    pins.push({ source: "apps/web/.bun-version", version: readFileSync(bunVersionPath, "utf8").trim() });
  }

  if (!existsSync(pkgPath)) {
    errors.push("missing apps/web/package.json");
  } else {
    const pkg = JSON.parse(readFileSync(pkgPath, "utf8"));
    const match = typeof pkg.packageManager === "string" ? pkg.packageManager.match(/^bun@(\S+)$/) : null;
    if (!match) errors.push("apps/web/package.json missing bun@<version> packageManager");
    else pins.push({ source: "apps/web/package.json", version: match[1] });
  }

  if (!existsSync(tearPkgPath)) {
    errors.push("missing verify/tear/package.json");
  } else {
    const pkg = JSON.parse(readFileSync(tearPkgPath, "utf8"));
    const match = typeof pkg.packageManager === "string" ? pkg.packageManager.match(/^bun@(\S+)$/) : null;
    if (!match) errors.push("verify/tear/package.json missing bun@<version> packageManager");
    else pins.push({ source: "verify/tear/package.json", version: match[1] });
  }

  if (!existsSync(ciPath)) {
    errors.push("missing .github/workflows/ci.yml");
  } else {
    const ci = readFileSync(ciPath, "utf8");
    const matches = [...ci.matchAll(/bun-version:\s*["']?([0-9]+\.[0-9]+\.[0-9]+)["']?/g)];
    if (matches.length === 0) errors.push(".github/workflows/ci.yml missing bun-version pins");
    for (const m of matches) pins.push({ source: ".github/workflows/ci.yml", version: m[1] });
  }

  if (!existsSync(dockerfilePath)) {
    errors.push("missing infra/docker/api.Dockerfile");
  } else {
    const dockerfile = readFileSync(dockerfilePath, "utf8");
    const match = dockerfile.match(/FROM\s+oven\/bun:([0-9]+\.[0-9]+\.[0-9]+)-alpine/);
    if (!match) errors.push("infra/docker/api.Dockerfile missing FROM oven/bun:<version>-alpine");
    else pins.push({ source: "infra/docker/api.Dockerfile", version: match[1] });
  }

  const versions = new Set(pins.map((p) => p.version));
  if (versions.size > 1) {
    const detail = pins.map((p) => `${p.source}=${p.version}`).join(", ");
    errors.push(`Bun version mismatch across pinned files: ${detail}`);
  }
  return errors;
}

export function checkStackBoundaries(root) {
  const errors = [];
  for (const dir of ["apps", "scripts", "infra"]) {
    const badFiles = walkFiles(join(root, dir), (_full, name) => {
      const ext = extname(name).toLowerCase();
      return ext === ".py" || ext === ".java";
    });
    for (const file of badFiles) {
      errors.push(`forbidden runtime file extension (.py/.java): ${toPosix(relative(root, file))}`);
    }
  }

  const pkgPath = join(root, "apps/web/package.json");
  if (existsSync(pkgPath)) {
    const pkg = JSON.parse(readFileSync(pkgPath, "utf8"));
    for (const section of ["dependencies", "devDependencies", "peerDependencies", "optionalDependencies"]) {
      const deps = pkg[section];
      if (!deps || typeof deps !== "object") continue;
      if ("next" in deps) {
        errors.push(`apps/web/package.json ${section} forbids Next.js dependency`);
      }
      for (const name of Object.keys(deps)) {
        const lower = name.toLowerCase();
        for (const token of FORBIDDEN_INFRA_TOKENS) {
          if (lower === token || lower.startsWith(`${token}-`) || lower.endsWith(`-${token}`)) {
            errors.push(`apps/web/package.json ${section} contains forbidden dependency ${name}`);
          }
        }
      }
    }
  }

  const infraFiles = ["compose.yaml", "compose.production.yaml"]
    .map((p) => join(root, p))
    .filter((p) => existsSync(p));
  const goMods = walkFiles(join(root, "apps"), (_full, name) => name === "go.mod");

  const tokenRegex = new RegExp(`\\b(${FORBIDDEN_INFRA_TOKENS.join("|")})\\b`, "i");
  for (const file of [...infraFiles, ...goMods]) {
    const content = readFileSync(file, "utf8");
    const lines = content.split(/\r?\n/);
    for (let i = 0; i < lines.length; i++) {
      const match = lines[i].match(tokenRegex);
      if (match) {
        errors.push(`${toPosix(relative(root, file))}:${i + 1} references forbidden infra ${match[1]}`);
      }
    }
  }
  return errors;
}

export function checkLiteRouterOnly(root) {
  const errors = [];
  const hostPattern = new RegExp(
    `https?://(?:[^/\\s"'\`]+\\.)?(?:${UPSTREAM_LLM_HOSTS.map((h) => h.replaceAll(".", "\\.")).join("|")})`,
    "i",
  );
  const sdkPattern = new RegExp(
    UPSTREAM_LLM_SDKS.map((s) => s.replaceAll(".", "\\.")).join("|"),
  );
  const appFiles = walkFiles(join(root, "apps"), (_full, name) => {
    const ext = extname(name);
    if (name.endsWith("_test.go") || name.endsWith(".test.mjs") || name.endsWith(".spec.js")) return false;
    return ext === ".go" || ext === ".js" || ext === ".mjs";
  });
  const infraFiles = walkFiles(join(root, "infra"), (_full, name) => {
    return !name.endsWith("_test.sh") && !name.endsWith(".md");
  });
  const rootConfigFiles = ["compose.yaml", "compose.production.yaml", ".env.example"]
    .map((p) => join(root, p))
    .filter((p) => existsSync(p));

  for (const file of [...appFiles, ...infraFiles, ...rootConfigFiles]) {
    const content = readFileSync(file, "utf8");
    const lines = content.split(/\r?\n/);
    for (let i = 0; i < lines.length; i++) {
      const line = lines[i];
      if (hostPattern.test(line) || sdkPattern.test(line)) {
        errors.push(`${toPosix(relative(root, file))}:${i + 1} references direct upstream LLM provider instead of LiteRouter`);
      }
    }
  }
  return errors;
}

export function checkMigrationTypes(root) {
  const errors = [];
  const dir = join(root, "db/migrations");
  const files = walkFiles(dir, (_full, name) => name.endsWith(".sql"));
  const floatRegex = /\b(?:FLOAT|FLOAT4|FLOAT8|REAL|DOUBLE\s+PRECISION)\b/i;
  const bareTimestampRegex = /(?<![A-Za-z0-9_])TIMESTAMP(?![A-Za-z0-9_])(?!\s+WITH\s+TIME\s+ZONE\b)/i;

  for (const file of files) {
    const stripped = stripSqlCommentsAndStrings(readFileSync(file, "utf8"));
    const lines = stripped.split(/\r?\n/);
    for (let i = 0; i < lines.length; i++) {
      const line = lines[i];
      const floatMatch = line.match(floatRegex);
      if (floatMatch) {
        errors.push(`${toPosix(relative(root, file))}:${i + 1} uses forbidden floating-point SQL type ${floatMatch[0]}; use NUMERIC`);
      }
      if (bareTimestampRegex.test(line)) {
        errors.push(`${toPosix(relative(root, file))}:${i + 1} uses bare TIMESTAMP without TIME ZONE; use TIMESTAMPTZ`);
      }
    }
  }
  return errors;
}

export function checkNoCanonicalHardDeletes(root) {
  const errors = [];
  const goFiles = walkFiles(join(root, "apps"), (_full, name) => name.endsWith(".go") && !name.endsWith("_test.go"));
  const sqlFiles = walkFiles(join(root, "db/migrations"), (_full, name) => name.endsWith(".sql"));
  const webFiles = walkFiles(join(root, "apps/web/app"), (_full, name) => name.endsWith(".js"));
  const pattern = new RegExp(`\\bDELETE\\s+FROM\\s+(?:${CANONICAL_TABLES.join("|")})\\b`, "gi");

  for (const file of [...goFiles, ...sqlFiles, ...webFiles]) {
    const raw = readFileSync(file, "utf8");
    const content = file.endsWith(".sql") ? stripSqlCommentsAndStrings(raw) : raw;
    for (const match of content.matchAll(pattern)) {
      const line = content.slice(0, match.index).split(/\r?\n/).length;
      const collapsed = match[0].replace(/\s+/g, " ");
      errors.push(`${toPosix(relative(root, file))}:${line} forbids hard-delete "${collapsed}" on canonical financial tables`);
    }
  }
  return errors;
}

export function checkTelegramDateFormatting(root) {
  const errors = [];
  const dir = join(root, "apps/worker/internal/telegram");
  const files = walkFiles(dir, (_full, name) => name.endsWith(".go") && !name.endsWith("_test.go"));
  const englishLayout = /\.Format\(\s*"[^"]*\b(?:Jan|January|Mon|Monday)\b[^"]*"\s*\)/g;
  const bespokeFullMonth = /"(?:Januari|Februari|Agustus|Oktober|Desember)"/;

  for (const file of files) {
    const content = readFileSync(file, "utf8");
    for (const match of content.matchAll(englishLayout)) {
      const line = content.slice(0, match.index).split(/\r?\n/).length;
      errors.push(`${toPosix(relative(root, file))}:${line} uses English month/weekday in time.Format; use formatIDDate/formatIDDateTime`);
    }
    const lines = content.split(/\r?\n/);
    for (let i = 0; i < lines.length; i++) {
      if (bespokeFullMonth.test(lines[i])) {
        errors.push(`${toPosix(relative(root, file))}:${i + 1} defines bespoke full Indonesian month names; reuse formatIDDate/reviewdomain.FormatIndonesianDate`);
      }
    }
  }
  return errors;
}

export function checkWebDialogsAndCopy(root) {
  const errors = [];
  const dir = join(root, "apps/web/app");
  const files = walkFiles(dir, (_full, name) => name.endsWith(".js"));
  const confirmAllowlist = new Set(["apps/web/app/analytics/page.js"]);
  const dialogRegex = /\bwindow\.(confirm|prompt)\s*\(/;
  const bannedRegex = new RegExp(`\\b(?:${BANNED_WEB_COPY.join("|")})\\b`, "i");

  for (const file of files) {
    const rel = toPosix(relative(root, file));
    const lines = readFileSync(file, "utf8").split(/\r?\n/);
    for (let i = 0; i < lines.length; i++) {
      const line = lines[i];
      const dialogMatch = line.match(dialogRegex);
      if (dialogMatch && !confirmAllowlist.has(rel)) {
        errors.push(`${rel}:${i + 1} uses ${dialogMatch[0]} instead of useDialogs`);
      }
      const copyMatch = line.match(bannedRegex);
      if (copyMatch) {
        errors.push(`${rel}:${i + 1} contains banned user-facing term "${copyMatch[0]}"`);
      }
    }
  }
  return errors;
}

export function checkWebSafeIntegerBigInt(root) {
  const errors = [];
  const dir = join(root, "apps/web/app");
  const files = walkFiles(dir, (_full, name) => name.endsWith(".js"));
  for (const file of files) {
    const content = readFileSync(file, "utf8");
    if (!/\bBigInt\s*\(/.test(content)) continue;
    const lines = content.split(/\r?\n/);
    for (let i = 0; i < lines.length; i++) {
      if (/\bNumber\.isInteger\s*\(/.test(lines[i])) {
        errors.push(`${toPosix(relative(root, file))}:${i + 1} mixes Number.isInteger with BigInt; use Number.isSafeInteger`);
      }
    }
  }
  return errors;
}

export function checkWebAriaSpan(root) {
  const errors = [];
  const dir = join(root, "apps/web/app");
  const files = walkFiles(dir, (_full, name) => name.endsWith(".js"));
  const rolelessAriaSpan = /<span(?![^>]*\brole=)[^>]*\baria-label=/g;
  for (const file of files) {
    const content = readFileSync(file, "utf8");
    for (const match of content.matchAll(rolelessAriaSpan)) {
      const line = content.slice(0, match.index).split(/\r?\n/).length;
      errors.push(`${toPosix(relative(root, file))}:${line} puts aria-label on a roleless <span>; use visible text or an explicit ARIA role`);
    }
  }
  return errors;
}

export function runAllChecks(root) {
  return [
    ...checkBunVersionParity(root),
    ...checkStackBoundaries(root),
    ...checkLiteRouterOnly(root),
    ...checkMigrationTypes(root),
    ...checkNoCanonicalHardDeletes(root),
    ...checkTelegramDateFormatting(root),
    ...checkWebDialogsAndCopy(root),
    ...checkWebSafeIntegerBigInt(root),
    ...checkWebAriaSpan(root),
  ];
}

function main() {
  const repoRoot = resolve(fileURLToPath(new URL("..", import.meta.url)));
  if (!existsSync(repoRoot) || !statSync(repoRoot).isDirectory()) {
    process.stderr.write("cannot locate repository root\n");
    process.exit(1);
  }
  const errors = runAllChecks(repoRoot);
  if (errors.length > 0) {
    process.stderr.write("Repository invariant checks failed:\n");
    for (const err of errors) process.stderr.write(`  - ${err}\n`);
    process.exit(1);
  }
  process.stdout.write("All repository invariant checks passed.\n");
}

if (process.argv[1] && resolve(process.argv[1]) === fileURLToPath(import.meta.url)) {
  main();
}
