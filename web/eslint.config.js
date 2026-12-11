// ESLint for web/ (docs/design.md -> Mechanical guardrails 2). Run by
// `just web-lint` (part of `just check`) with --max-warnings 0.
// `scripts/lint-canaries.mjs` proves each guardrail rule still fires.
//
// Inline configuration (`eslint-disable` comments) is off: a rule that is
// wrong for the code base is changed here, in review, not silenced in place.
import js from "@eslint/js";
import { defineConfig } from "eslint/config";
import reactHooks from "eslint-plugin-react-hooks";
import globals from "globals";
import tseslint from "typescript-eslint";

// The network is reached only through the generated client in src/api.
const networkGlobals = ["fetch", "XMLHttpRequest", "WebSocket", "EventSource"].map((name) => ({
  name,
  message: "Call the API through the generated client (src/api), never the network directly.",
}));
// ESLint is syntactic: an alias (`const w = window; w.fetch()`) or
// `Reflect.get` is not caught. Review catches those.
const networkProperties = [
  ...["window", "globalThis", "self"].flatMap((object) =>
    networkGlobals.map(({ name, message }) => ({ object, property: name, message })),
  ),
  { object: "navigator", property: "sendBeacon", message: networkGlobals[0]?.message ?? "" },
];

export default defineConfig(
  // Generated code is never linted or edited; `just gen` writes it.
  { ignores: ["dist/", "src/api/gen/", "playwright-report/", "test-results/"] },
  {
    linterOptions: { noInlineConfig: true, reportUnusedDisableDirectives: "error" },
  },
  js.configs.recommended,
  tseslint.configs.strictTypeChecked,
  tseslint.configs.stylisticTypeChecked,
  {
    languageOptions: {
      parserOptions: { projectService: true, tsconfigRootDir: import.meta.dirname },
    },
    rules: {
      // The two bans the design names explicitly; also in strictTypeChecked,
      // stated here so a preset change cannot drop them.
      "@typescript-eslint/no-explicit-any": "error",
      "@typescript-eslint/no-non-null-assertion": "error",
      "@typescript-eslint/ban-ts-comment": ["error", { minimumDescriptionLength: 10 }],
      "@typescript-eslint/consistent-type-imports": "error",
      // Mechanical guardrails 9, the same limits golangci-lint applies to Go
      // (funlen, revive file-length-limit): every line counts.
      "max-lines": ["error", { max: 500, skipBlankLines: false, skipComments: false }],
      "max-lines-per-function": [
        "error",
        { max: 80, skipBlankLines: false, skipComments: false, IIFEs: true },
      ],
    },
  },
  { ...reactHooks.configs.flat.recommended, files: ["src/**/*.{ts,tsx}"] },
  {
    files: ["src/**/*.{ts,tsx}"],
    languageOptions: { globals: globals.browser },
    rules: {
      "no-restricted-globals": ["error", ...networkGlobals],
      "no-restricted-properties": ["error", ...networkProperties],
    },
  },
  {
    // The API layer is the one place that may touch the network.
    files: ["src/api/**/*.{ts,tsx}"],
    rules: { "no-restricted-globals": "off", "no-restricted-properties": "off" },
  },
  {
    files: ["*.{js,cjs,ts}", "e2e/**/*.ts", "scripts/**/*.{js,mjs}"],
    languageOptions: { globals: globals.node },
  },
);
