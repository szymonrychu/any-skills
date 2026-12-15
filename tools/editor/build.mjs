// Builds internal/web/static/editor.min.js from src/editor.js with the pinned
// packages of package-lock.json, and writes editor.VERSION (every bundled
// package with its version, and the bundle's sha256) and editor.LICENSE (every
// bundled package's licence text). Fails when a bundled package is not MIT.
// Usage: node build.mjs (from tools/editor, after npm ci --ignore-scripts).
import { build } from "esbuild";
import { createHash } from "node:crypto";
import { existsSync, readdirSync, readFileSync, writeFileSync } from "node:fs";
import path from "node:path";
import { fileURLToPath } from "node:url";

const here = path.dirname(fileURLToPath(import.meta.url));
const staticDir = path.join(here, "..", "..", "internal", "web", "static");
const out = path.join(staticDir, "editor.min.js");
const ALLOWED = new Set(["MIT"]);

const result = await build({
  absWorkingDir: here,
  entryPoints: ["src/editor.js"],
  outfile: out,
  bundle: true,
  minify: true,
  // lang-markdown imports lang-html only to highlight HTML inside markdown;
  // the stub keeps it, lang-css and lang-javascript out of the bundle.
  alias: { "@codemirror/lang-html": "./src/html-stub.js" },
  format: "iife",
  target: "es2020",
  legalComments: "none",
  charset: "utf8",
  metafile: true,
  logLevel: "warning",
});

// The packages esbuild put into the bundle, from the paths of its inputs.
const dirs = new Set();
for (const input of Object.keys(result.metafile.inputs)) {
  const i = input.lastIndexOf("node_modules/");
  if (i < 0) continue;
  const rest = input.slice(i + "node_modules/".length).split("/");
  const name = rest[0].startsWith("@") ? rest[0] + "/" + rest[1] : rest[0];
  dirs.add(path.join(here, input.slice(0, i), "node_modules", name));
}

const pkgs = [...dirs].map((dir) => {
  const pj = JSON.parse(readFileSync(path.join(dir, "package.json"), "utf8"));
  const lic = typeof pj.license === "string" ? pj.license : "";
  const file = readdirSync(dir).find((f) => /^(licen[cs]e|copying)(\.(md|txt))?$/i.test(f));
  return { name: pj.name, version: pj.version, license: lic, text: file ? readFileSync(path.join(dir, file), "utf8") : "" };
}).sort((a, b) => (a.name < b.name ? -1 : a.name > b.name ? 1 : 0));

const bad = pkgs.filter((p) => !ALLOWED.has(p.license) || !p.text.trim());
if (bad.length) {
  for (const p of bad) console.error(`${p.name} ${p.version}: licence "${p.license}"${p.text.trim() ? "" : " without a licence file"} is not allowed`);
  process.exit(1);
}

const bundle = readFileSync(out);
const sha = createHash("sha256").update(bundle).digest("hex");
const version = [
  "CodeMirror 6 editor bundle, built by tools/editor/build.mjs with esbuild from these npm packages:",
  ...pkgs.map((p) => `${p.name} ${p.version} (${p.license})`),
  `sha256 ${sha}`,
  "license: editor.LICENSE",
  "",
].join("\n");
const license = pkgs.map((p) => `${p.name} ${p.version}\n\n${p.text.trim()}\n`).join("\n----------------------------------------------------------------\n\n");
writeFileSync(path.join(staticDir, "editor.VERSION"), version);
writeFileSync(path.join(staticDir, "editor.LICENSE"), license);
if (!existsSync(out)) process.exit(1);
console.log(`editor.min.js ${bundle.length} bytes, ${pkgs.length} packages, sha256 ${sha}`);
