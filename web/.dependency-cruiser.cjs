// Module boundaries for web/ (docs/design.md -> Mechanical guardrails 1).
// Human-owned (.github/CODEOWNERS): never loosen a rule to get a change
// through. Run by `just web-lint`; `scripts/lint-canaries.mjs` proves each
// rule still fires.
//
// Layers: src/app (shell and routes) composes src/features/<screen>;
// features use src/api (the generated client), src/components and src/lib.
/** @type {import('dependency-cruiser').IConfiguration} */
module.exports = {
  forbidden: [
    {
      name: "no-cross-feature",
      comment: "A feature never imports another feature; compose them in src/app.",
      severity: "error",
      from: { path: "^src/features/([^/]+)/" },
      to: { path: "^src/features/", pathNot: "^src/features/$1/" },
    },
    {
      name: "network-only-through-api",
      comment:
        "Only src/api may import an HTTP client; everything else calls the generated client. " +
        "(Network globals such as fetch are banned by ESLint.)",
      severity: "error",
      from: { path: "^src/", pathNot: "^src/api/" },
      to: { path: "node_modules/(openapi-fetch|axios|ky|ofetch|undici|node-fetch|cross-fetch|isomorphic-fetch|superagent|got)/" },
    },
    {
      name: "generated-client-through-api",
      comment: "Import the API from src/api (its index), not from the generated files directly.",
      severity: "error",
      from: { path: "^src/", pathNot: "^src/api/" },
      to: { path: "^src/api/gen/" },
    },
    {
      name: "shared-code-is-feature-free",
      comment: "src/api, src/components and src/lib are shared: they import no feature and not the app shell.",
      severity: "error",
      from: { path: "^src/(api|components|lib)/" },
      to: { path: "^src/(features|app)/" },
    },
    {
      name: "features-do-not-import-the-shell",
      comment: "The shell imports features, never the other way round.",
      severity: "error",
      from: { path: "^src/features/" },
      to: { path: "^src/app/" },
    },
    {
      name: "no-circular",
      severity: "error",
      from: {},
      to: { circular: true },
    },
    {
      name: "not-to-unresolvable",
      severity: "error",
      from: {},
      to: { couldNotResolve: true },
    },
    {
      name: "no-dev-deps-in-app-code",
      comment: "Shipped code may not import devDependencies (tests may).",
      severity: "error",
      from: { path: "^src/", pathNot: "\\.test\\.tsx?$" },
      to: { dependencyTypes: ["npm-dev"], dependencyTypesNot: ["type-only"] },
    },
  ],
  options: {
    doNotFollow: { path: "node_modules" },
    tsPreCompilationDeps: true,
    tsConfig: { fileName: "tsconfig.app.json" },
    enhancedResolveOptions: {
      exportsFields: ["exports"],
      conditionNames: ["import", "require", "node", "default", "types"],
      extensions: [".ts", ".tsx", ".js", ".mjs", ".cjs", ".json"],
      mainFields: ["module", "main", "types", "typings"],
    },
  },
};
