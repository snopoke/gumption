// Prove that each web guardrail still fires (docs/design.md -> Mechanical
// guardrails 1 and 2): ESLint rules, dependency-cruiser rules, and the
// TypeScript strictness flags in tsconfig.app.json (`tsc` cases, which name
// the TS error code the flag produces). For each case, copy web/ (without node_modules,
// which is linked) to a temporary directory, add the canary files, run the
// linter the case names and require a failure that names the rule. A control
// run on the unmodified copy must pass, so a failure means the canary, not
// the tree. The project itself is never modified.
//
// Run by `just web-lint-canaries` (part of `just check`).
import { spawnSync } from "node:child_process";
import { cpSync, mkdtempSync, mkdirSync, rmSync, symlinkSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { dirname, join, relative } from "node:path";
import { fileURLToPath } from "node:url";

const WEB = join(dirname(fileURLToPath(import.meta.url)), "..");

/**
 * @typedef {"eslint" | "depcruise" | "tsc"} Tool
 * @typedef {{ name: string, tool: Tool, files: Record<string, string>, rule: string }} Case
 */

/** @type {Case[]} */
const CASES = [
  {
    name: "explicit any",
    tool: "eslint",
    files: { "src/features/zzcanary/a.ts": "export const x: any = 1;\n" },
    rule: "@typescript-eslint/no-explicit-any",
  },
  {
    name: "non-null assertion",
    tool: "eslint",
    files: {
      "src/features/zzcanary/a.ts":
        "export function f(a: string | undefined): number {\n  return a!.length;\n}\n",
    },
    rule: "@typescript-eslint/no-non-null-assertion",
  },
  {
    // noInlineConfig turns the directive into a warning that quotes the rule
    // name; this proves disables are flagged (and fail --max-warnings 0).
    name: "inline disable is flagged",
    tool: "eslint",
    files: {
      "src/features/zzcanary/a.ts":
        "// eslint-disable-next-line @typescript-eslint/no-explicit-any\nexport const x: any = 1;\n",
    },
    rule: "@typescript-eslint/no-explicit-any",
  },
  {
    name: "fetch in a feature",
    tool: "eslint",
    files: { "src/features/zzcanary/a.ts": 'export const p = fetch("/api/v1/x");\n' },
    rule: "no-restricted-globals",
  },
  {
    name: "window.fetch in shared code",
    tool: "eslint",
    files: { "src/lib/zzcanary.ts": 'export const p = window.fetch("/api/v1/x");\n' },
    rule: "no-restricted-properties",
  },
  {
    name: "EventSource in the app shell",
    tool: "eslint",
    files: { "src/app/zzcanary.ts": 'export const s = new EventSource("/api/v1/x");\n' },
    rule: "no-restricted-globals",
  },
  {
    name: "navigator.sendBeacon",
    tool: "eslint",
    files: { "src/features/zzcanary/a.ts": 'export const ok = navigator.sendBeacon("/api/v1/x");\n' },
    rule: "no-restricted-properties",
  },
  {
    // Mechanical guardrails 9: 501 lines, one over the limit.
    name: "file over 500 lines",
    tool: "eslint",
    files: {
      "src/features/zzcanary/a.ts": Array.from({ length: 501 }, (_, i) => `export const v${String(i)} = ${String(i)};`).join("\n") + "\n",
    },
    rule: "max-lines",
  },
  {
    // A function of 81 lines: its signature, 79 statements, and the brace.
    name: "function over 80 lines",
    tool: "eslint",
    files: {
      "src/features/zzcanary/a.ts":
        "export function f(): number {\n  let n = 0;\n" + "  n += 1;\n".repeat(77) + "  return n;\n}\n",
    },
    rule: "max-lines-per-function",
  },
  {
    name: "strict: implicit any",
    tool: "tsc",
    files: { "src/features/zzcanary/a.ts": "export function f(a) {\n  return a;\n}\n" },
    rule: "TS7006",
  },
  {
    name: "strict: null into string",
    tool: "tsc",
    files: { "src/features/zzcanary/a.ts": "export const s: string = null;\n" },
    rule: "TS2322",
  },
  {
    name: "noUncheckedIndexedAccess",
    tool: "tsc",
    files: {
      "src/features/zzcanary/a.ts": "const xs: string[] = [];\nexport const s: string = xs[0];\n",
    },
    rule: "TS2322",
  },
  {
    name: "exactOptionalPropertyTypes",
    tool: "tsc",
    files: {
      "src/features/zzcanary/a.ts": "export const o: { a?: string } = { a: undefined };\n",
    },
    rule: "TS2375",
  },
  {
    name: "feature imports another feature",
    tool: "depcruise",
    files: { "src/features/zzcanary/a.ts": 'export { OverviewPage } from "@/features/overview";\n' },
    rule: "no-cross-feature",
  },
  {
    name: "feature imports another feature by relative path",
    tool: "depcruise",
    files: { "src/features/zzcanary/a.ts": 'export { ServerStatus } from "../health/ServerStatus";\n' },
    rule: "no-cross-feature",
  },
  {
    name: "feature imports an HTTP client",
    tool: "depcruise",
    files: {
      "src/features/zzcanary/a.ts":
        'import createClient from "openapi-fetch";\nexport const c = createClient({});\n',
    },
    rule: "network-only-through-api",
  },
  {
    name: "feature imports generated code directly",
    tool: "depcruise",
    files: { "src/features/zzcanary/a.ts": 'export type { paths } from "@/api/gen/schema.gen";\n' },
    rule: "generated-client-through-api",
  },
  {
    name: "shared component imports a feature",
    tool: "depcruise",
    files: { "src/components/zzcanary.ts": 'export { OverviewPage } from "@/features/overview";\n' },
    rule: "shared-code-is-feature-free",
  },
  {
    name: "feature imports the app shell",
    tool: "depcruise",
    files: { "src/features/zzcanary/a.ts": 'export { App } from "@/app/App";\n' },
    rule: "features-do-not-import-the-shell",
  },
  {
    name: "app code imports a devDependency",
    tool: "depcruise",
    files: { "src/lib/zzcanary.ts": 'import { expect } from "vitest";\nexport const e = expect;\n' },
    rule: "no-dev-deps-in-app-code",
  },
  {
    name: "import cycle",
    tool: "depcruise",
    files: {
      "src/lib/zzcanary-a.ts": 'import { b } from "./zzcanary-b";\nexport const a = (): number => b() + 1;\n',
      "src/lib/zzcanary-b.ts": 'import { a } from "./zzcanary-a";\nexport const b = (): number => a() + 1;\n',
    },
    rule: "no-circular",
  },
];

/** @param {string} dir */
function copyWeb(dir) {
  cpSync(WEB, dir, {
    recursive: true,
    filter: (src) => {
      const rel = relative(WEB, src);
      return !/^(node_modules|dist|test-results|playwright-report)(\/|$)/.test(rel);
    },
  });
  symlinkSync(join(WEB, "node_modules"), join(dir, "node_modules"), "dir");
}

/**
 * @param {string} dir
 * @param {Tool} tool
 * @param {string[]} files
 */
function run(dir, tool, files) {
  /** @type {Record<Tool, string[]>} */
  const commands = {
    eslint: ["eslint", "--max-warnings", "0", "--no-cache", ...(files.length > 0 ? files : ["."])],
    depcruise: ["depcruise", "--config", ".dependency-cruiser.cjs", "src"],
    tsc: ["tsc", "-p", "tsconfig.app.json", "--noEmit", "--pretty", "false"],
  };
  const args = commands[tool];
  const bin = join(dir, "node_modules", ".bin", /** @type {string} */ (args[0]));
  const proc = spawnSync(bin, args.slice(1), { cwd: dir, encoding: "utf8" });
  return { status: proc.status, out: `${proc.stdout}${proc.stderr}` };
}

/** @type {string[]} */
const problems = [];
const base = mkdtempSync(join(tmpdir(), "web-lint-canaries-"));
try {
  const control = join(base, "control");
  copyWeb(control);
  for (const tool of /** @type {const} */ (["eslint", "depcruise", "tsc"])) {
    const res = run(control, tool, []);
    if (res.status !== 0) {
      problems.push(`control: ${tool} fails on the unmodified tree:\n${res.out}`);
    }
  }
  CASES.forEach((c, i) => {
    const dir = join(base, `case-${String(i)}`);
    copyWeb(dir);
    for (const [path, source] of Object.entries(c.files)) {
      mkdirSync(dirname(join(dir, path)), { recursive: true });
      writeFileSync(join(dir, path), source);
    }
    const res = run(dir, c.tool, c.tool === "eslint" ? Object.keys(c.files) : []);
    if (res.status === 0) {
      problems.push(`${c.name}: ${c.tool} passed, want a ${c.rule} failure`);
    } else if (!res.out.includes(c.rule)) {
      problems.push(`${c.name}: ${c.tool} failed without naming ${c.rule}:\n${res.out}`);
    }
  });
} finally {
  rmSync(base, { recursive: true, force: true });
}

if (problems.length > 0) {
  for (const p of problems) console.error(`web lint canaries: ${p}`);
  console.error(`web lint canaries: ${String(problems.length)} problem(s)`);
  process.exit(1);
}
console.log(`web lint canaries: ok (${String(CASES.length)} cases)`);
