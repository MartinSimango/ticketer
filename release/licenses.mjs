// Prints THIRD_PARTY_LICENSES.txt: the name, version and licence texts of
// everything of others in the files of a release. What that is comes from the
// tools that build them, not from a list kept by hand:
//
//   Go    the modules of the packages linked in, on any platform, and Go itself
//   npm   the packages with code in the web UI's bundle, and the components of
//         coss ui, which are copied into its source
//
// It fails if one of them has no licence file, or a licence that nobody has
// looked at. Needs apps/web/node_modules.
import { execFileSync } from "node:child_process";
import { existsSync, globSync, readdirSync, readFileSync, statSync } from "node:fs";
import { createRequire } from "node:module";
import { dirname, join, resolve } from "node:path";
import { fileURLToPath, pathToFileURL } from "node:url";

const root = fileURLToPath(new URL("..", import.meta.url));

// The licences that need no more than their texts, which come with the program.
// OFL-1.1 is for fonts: it only forbids selling them by themselves.
// MPL-2.0 is weaker than the GPL: it covers only its own files. It also asks to
// say where their source is, which this file does for everything.
const accepted = new Set(
  "0BSD Apache-2.0 BSD-2-Clause BSD-3-Clause BSL-1.0 CC0-1.0 ISC LLVM-exception MIT MIT-0 MPL-2.0 OFL-1.1 Unicode-3.0 Unlicense Zlib".split(" "),
);

const run = (command, args, options) =>
  execFileSync(command, args, { cwd: root, encoding: "utf8", maxBuffer: 1 << 30, ...options });
const compare = (a, b) => (a < b ? -1 : a > b ? 1 : 0);

const isLicence = (name) =>
  /licen[cs]e|^copying|^notice|^copyright|^patents|third.?party/i.test(name) &&
  !/\.(go|rs|[cm]?[jt]sx?|json|toml|ya?ml|html|png|svg)$/i.test(name);

// licenceFiles lists those directly in dir, and in a folder like LICENSES.
function licenceFiles(dir) {
  return readdirSync(dir).filter(isLicence).sort(compare).flatMap((name) => {
    const path = join(dir, name);
    if (!statSync(path).isDirectory()) return [path];
    return readdirSync(path).sort(compare).map((file) => join(path, file));
  });
}

const packages = new Map(); // by kind, name and version

// add takes the licence texts, or the files that have them.
function add(p, texts) {
  const { kind, name, version, licence } = p;
  const fail = (why) => {
    throw new Error(`${kind} package ${name} ${version} ${why}. See release/licenses.mjs`);
  };
  if (licence !== undefined) {
    const ids = licence.match(/[A-Za-z0-9][\w.-]*/g) ?? [];
    const unknown = ids.filter((id) => !["OR", "AND", "WITH"].includes(id) && !accepted.has(id));
    if (ids.length === 0 || unknown.length > 0) fail(`has a licence to look at: "${licence}"`);
  }
  if (texts.length === 0) fail("has no licence file");
  p.texts = texts.map((text) => text.replace(/\r\n?/g, "\n").replace(/[ \t]+$/gm, "").replace(/^\n+|\n+$/g, ""));
  if (p.texts.some((text) => text === "")) fail("has an empty licence file");
  // Go modules don't say which licence they have, so look for those that ask for
  // more. modernc.org/sqlite also lists what its tests and tools use, under MPL-2.0
  // for one; what is linked in has a section of its own.
  const linked = (text) => text.match(/^# Third-Party Licenses\n.*?\n## 1\. Components linked into your program\n(.*?)\n## 2\. /s)?.[1] ?? text;
  if (licence === undefined && p.texts.some((text) => /\b[AL]?GPL|\bMPL|\bGNU\s+(\w+\s+)?General\s+Public|Mozilla\s+Public/i.test(linked(text)))) {
    fail("has a licence to look at");
  }
  packages.set([kind, name, version].join(" "), p);
}
const read = (files) => [...new Set(files)].map((file) => readFileSync(file, "utf8"));

// Go
{
  const goroot = run("go", ["env", "GOROOT"]).trim();
  // Homebrew has the licence one level up.
  const licence = [join(goroot, "LICENSE"), join(goroot, "..", "LICENSE")].find((file) => existsSync(file));
  if (!licence) throw new Error(`Go has no licence file in ${goroot}`);
  add(
    { kind: "Go", name: "Go, its runtime and standard library", version: run("go", ["env", "GOVERSION"]).trim(), source: "https://go.dev/dl/" },
    read([licence, join(goroot, "PATENTS")]),
  );

  const modules = new Map();
  for (const GOOS of ["darwin", "linux", "windows"]) {
    for (const GOARCH of ["arm64", "amd64"]) {
      const format = "{{with .Module}}{{if not .Main}}{{.Path}}\t{{.Version}}\t{{.Dir}}\t{{$.Dir}}{{end}}{{end}}";
      const env = { ...process.env, CGO_ENABLED: "0", GOOS, GOARCH };
      const out = run("go", ["list", "-deps", "-tags", "webui", "-f", format, "./cmd/ticketer"], { env });
      for (const line of out.split("\n").filter(Boolean)) {
        const [name, version, dir, packageDir] = line.split("\t");
        if (!modules.has(name)) modules.set(name, { version, dir, files: new Set() });
        // Also those between the module's folder and the package's.
        for (let d = packageDir; ; d = dirname(d)) {
          for (const file of licenceFiles(d)) modules.get(name).files.add(file);
          if (d === dir) break;
        }
      }
    }
  }
  for (const [name, { version, files }] of modules) {
    add({ kind: "Go", name, version, source: `https://pkg.go.dev/${name}@${version}` }, read([...files].sort(compare)));
  }
}

// npm
{
  const web = join(root, "apps/web");
  const require = createRequire(join(web, "package.json"));
  const { build } = await import(pathToFileURL(require.resolve("vite")).href);
  const ofVite = createRequire(require.resolve("vite"));
  const folder = (file) => file.match(/^.*\/node_modules\/(@[^/]+\/)?[^/]+/)?.[0];
  const folders = new Set();

  // The code comes from a build that writes nothing.
  await build({
    root: web,
    logLevel: "error",
    build: { write: false },
    plugins: [
      {
        name: "list",
        generateBundle(_, bundle) {
          for (const file of Object.values(bundle)) {
            const sources =
              file.type === "chunk"
                ? Object.entries(file.modules).filter(([, m]) => m.renderedLength > 0).map(([id]) => id)
                : file.originalFileNames.map((name) => resolve(web, name));
            for (const id of sources) {
              if (id.startsWith("\0vite/")) folders.add(folder(require.resolve("vite")));
              else if (id.startsWith("\0rolldown/")) folders.add(folder(ofVite.resolve("rolldown")));
              else if (id.includes("/node_modules/")) folders.add(folder(id));
              else if (file.type === "chunk" && !id.startsWith(join(web, "src/"))) {
                throw new Error(`don't know which package ${JSON.stringify(id)} in the web UI is from`);
              }
            }
          }
        },
      },
    ],
  });
  // Tailwind replaces the imports in stylesheets before the build sees them.
  for (const file of globSync("src/**/*.css", { cwd: web })) {
    for (const [, name] of readFileSync(join(web, file), "utf8").matchAll(/@(?:import|plugin)\s+(?:url\()?["']((?:@[^/"']+\/)?[^./"'][^/"']*)/g)) {
      folders.add(join(web, "node_modules", name));
    }
  }
  for (const dir of folders) {
    const { name, version, license: licence = "" } = JSON.parse(readFileSync(join(dir, "package.json"), "utf8"));
    // What rolldown and Vite bundle themselves isn't in the few lines they add.
    const files = licenceFiles(dir).filter((file) => name !== "rolldown" || !file.endsWith("THIRD-PARTY-LICENSE"));
    const texts = read(files).map((text) => (name === "vite" ? text.split("\n# Licenses of bundled dependencies")[0] : text));
    add({ kind: "npm", name, version, licence, source: `https://www.npmjs.com/package/${name}/v/${version}` }, texts);
  }
}

// Copied into the web UI's own source, so no package says so.
{
  const licence = join(root, "apps/web/src/components/ui/LICENSE");
  add({ kind: "npm", name: "coss ui", version: "(changed for Ticketer)", licence: "MIT", source: "https://github.com/cosscom/ui" }, read([licence]));
}

// Many share a text word for word, so each is there once, with a number.
const sorted = [...packages.values()].sort((a, b) => compare(a.name.toLowerCase(), b.name.toLowerCase()) || compare(a.version, b.version));
const numbers = new Map();
const lines = [];
for (const [kind, title] of [
  ["Go", "In the program ticketer"],
  ["npm", "In the web UI, which is inside the program"],
]) {
  const members = sorted.filter((p) => p.kind === kind);
  if (members.length === 0) throw new Error(`found nothing for: ${title}`);
  lines.push("", title, "-".repeat(title.length), "");
  for (const { name, version, licence, source, texts } of members) {
    const refs = [...new Set(texts)].map((text) => {
      if (!numbers.has(text)) numbers.set(text, numbers.size + 1);
      return `[${numbers.get(text)}]`;
    });
    lines.push(`${name} ${version}${licence ? `, ${licence}` : ""}`, `    ${source}`, `    Texts: ${refs.join(" ")}`);
  }
}

const rule = "=".repeat(78);
console.log(`Software of others in Ticketer
==============================

Ticketer contains the software listed here, unchanged unless it says so. Some of it
is only in the program for one system. The numbers are those of the licences and
notices below. The source code is at the address given with each; for what is under
the Mozilla Public License 2.0, "MPL-2.0", you have a right to it under that
licence. Where it says OR, the licence is the one you prefer.

This file is about the software of others only, not about Ticketer's own.
${lines.join("\n")}
`);
for (const [text, number] of numbers) console.log(`${rule}\n[${number}]\n${rule}\n\n${text}\n`);
