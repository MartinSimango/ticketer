// Prints THIRD_PARTY_LICENSES.txt: the name, version and licence texts of
// everything of others in the files of a release. What that is comes from the
// tools that build them, not from a list kept by hand:
//
//   Go    the modules of the packages linked in, on any platform, and Go itself
//   npm   the packages with code in the web UI's bundle, and the components of
//         coss ui, which are copied into its source
//   Rust  the crates linked into the app, on every kind of computer, and Rust's
//         standard library. Not build scripts and procedural macros: they run
//         when it is built, and aren't in it.
//
// It fails if one of them has no licence file and no exception below, or a
// licence that nobody has looked at. Needs apps/web/node_modules, and Rust with
// all of the targets below.
import { execFileSync } from "node:child_process";
import { existsSync, globSync, readdirSync, readFileSync, statSync } from "node:fs";
import { createRequire } from "node:module";
import { dirname, join, resolve } from "node:path";
import { fileURLToPath, pathToFileURL } from "node:url";

const root = fileURLToPath(new URL("..", import.meta.url));
const targets = [
  "aarch64-apple-darwin",
  "x86_64-apple-darwin",
  "aarch64-unknown-linux-gnu",
  "x86_64-unknown-linux-gnu",
  "x86_64-pc-windows-msvc",
];

// The licences that need no more than their texts, which come with the program.
// OFL-1.1 is for fonts: it only forbids selling them by themselves.
// MPL-2.0 is weaker than the GPL: it covers only its own files. It also asks to
// say where their source is, which this file does for everything.
const accepted = new Set(
  "0BSD Apache-2.0 BSD-2-Clause BSD-3-Clause BSL-1.0 CC0-1.0 ISC LLVM-exception MIT MIT-0 MPL-2.0 OFL-1.1 Unicode-3.0 Unlicense Zlib".split(" "),
);

// Packages that lack a licence file, with why another one is right for them.
const own = (...names) => names.map((name) => join(root, "release/licenses", name));
const exceptions = [
  {
    applies: (p) => p.repository === "https://github.com/madsmtm/objc2",
    files: () => own("objc2-LICENSE.md", "objc2-LICENSE-MIT.txt"),
    reason: "the package has no licence file; these are from its repository",
  },
  {
    applies: (p) => p.kind === "Rust" && p.name === "alloc-stdlib",
    files: () => crateFiles("alloc-no-stdlib"),
    reason: "the package has no licence file; this is from alloc-no-stdlib, of the same repository",
  },
  {
    applies: (p) => p.kind === "Rust" && p.name === "dlopen2",
    files: () => own("dlopen2-LICENSE"),
    reason: "the package has no licence file; this is from its repository",
  },
  {
    applies: (p) => p.kind === "Rust" && /^webview2-com(-sys)?$/.test(p.name),
    files: () => own("webview2-rs-LICENSE"),
    reason: "the package has no licence file; this is from its repository",
  },
  // Rust's list of its library's crates leaves these out.
  ...["adler2", "miniz_oxide"].map((name) => ({
    applies: (p) => p.kind === "Rust library" && p.name === name,
    files: () => crateFiles(name),
    reason: "part of Rust's library, whose notices leave it out; this is from the package",
  })),
  ...["addr2line", "object"].map((name) => ({
    applies: (p) => p.kind === "Rust library" && p.name === name,
    files: () => own(`${name}-LICENSE-MIT`),
    reason: "part of Rust's library, whose notices leave it out; this is from its repository",
  })),
];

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
const usedExceptions = new Set();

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
  if (texts.length === 0) {
    const exception = exceptions.find((e) => e.applies(p));
    if (!exception) fail("has no licence file");
    usedExceptions.add(exception);
    p.reason = exception.reason;
    texts = exception.files().map((file) => readFileSync(file, "utf8"));
  }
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

// Rust
const crates = new Map();
for (const target of targets) {
  // "cargo tree" knows what is linked for this target; "cargo metadata" also has
  // what only procedural macros and other features need, but knows the folders.
  const options = { cwd: join(root, "src-tauri") };
  const select = ["--locked", "--features=custom-protocol"];
  const { packages: known } = JSON.parse(run("cargo", ["metadata", "--format-version=1", `--filter-platform=${target}`, ...select], options));
  const tree = run("cargo", ["tree", "--edges=normal,no-proc-macro", "--prefix=none", "--format={p}", `--target=${target}`, ...select], options);
  for (const line of new Set(tree.split("\n").filter(Boolean).map((l) => l.replace(/ \(\*\)$/, "")))) {
    const [name, version] = line.split(" ");
    const [crate, another] = known.filter((c) => c.name === name && `v${c.version}` === version);
    if (!crate || another) throw new Error(`can't tell which crate ${line} is`);
    if (crate.name !== "ticketer-desktop") crates.set(crate.id, crate);
  }
}
function crateFiles(name) {
  const crate = [...crates.values()].find((c) => c.name === name);
  if (!crate) throw new Error(`the crate ${name}, whose licence file others use, is gone`);
  return licenceFiles(dirname(crate.manifest_path));
}
for (const { name, version, license, license_file, repository, manifest_path } of crates.values()) {
  const files = licenceFiles(dirname(manifest_path));
  if (license_file) files.push(join(dirname(manifest_path), license_file));
  add({ kind: "Rust", name, version, repository, licence: (license ?? "").replaceAll("/", " OR "), source: `https://crates.io/crates/${name}/${version}` }, read(files));
}

// Rust's standard library: its own notices, and those of the crates that are
// compiled for the app.
{
  const sysroot = run("rustc", ["--print", "sysroot"]).trim();
  const docs = join(sysroot, "share/doc/rust");
  const [inTree, ...outside] = readFileSync(join(docs, "COPYRIGHT-library.html"), "utf8").split("<h3>📦 ");
  const text = (html) =>
    html.replace(/<[^>]*>/g, "").replace(/&#(\d+);/g, (_, n) => String.fromCodePoint(n)).replace(/&lt;/g, "<").replace(/&gt;/g, ">").replace(/&quot;/g, '"').replace(/&amp;/g, "&");
  const notices = text(inTree.slice(inTree.indexOf('<h2 id="in-tree-files">'), inTree.indexOf('<h2 id="out-of-tree-dependencies">')))
    .split("\n").map((line) => line.trimEnd()).filter(Boolean).join("\n");
  const ids = new Set([...notices.matchAll(/License: (.*)/g)].flatMap(([, licence]) => licence.match(/[\w.-]+/g)));
  const licence = [...ids].filter((id) => !["AND", "OR"].includes(id)).sort(compare);
  if (licence.length < 2) throw new Error("can't read the notices of Rust's standard library");
  add(
    { kind: "Rust library", name: "Rust, its standard library", version: run("rustc", ["--version"]).split(" ")[1], licence: licence.join(" AND "), source: "https://github.com/rust-lang/rust" },
    [notices, ...read(licence.map((id) => join(docs, "licenses", `${id}.txt`)))],
  );

  const compiled = new Set();
  for (const target of targets) {
    const names = readdirSync(join(sysroot, "lib/rustlib", target, "lib")).flatMap((file) => file.match(/^lib(.+)-[0-9a-f]+\.rlib$/)?.[1] ?? []);
    if (!names.includes("std")) throw new Error(`Rust's library for ${target} is missing: rustup target add ${target}`);
    for (const name of names) compiled.add(name);
  }
  const ofRust = /^(core|alloc|std|std_detect|proc_macro|test|unwind|sysroot|compiler_builtins|profiler_builtins|panic_\w+|rustc_std_workspace_\w+)$/;
  for (const name of [...compiled].filter((n) => !ofRust.test(n))) {
    const listed = outside.filter((html) => html.slice(0, html.indexOf("</h3>")).replace(/-\d.*$/, "").replaceAll("-", "_") === name);
    if (listed.length === 0) {
      add({ kind: "Rust library", name, version: "(of the Rust version above)", source: `https://crates.io/crates/${name}` }, []);
    }
    for (const html of listed) {
      const [, crate, version] = html.match(/^(.+?)-(\d.*?)<\/h3>/);
      const licence = text(html.match(/<b>License:<\/b>(.*?)<\/p>/)[1]).trim().replaceAll("/", " OR ");
      add(
        { kind: "Rust library", name: crate, version, licence, source: `https://crates.io/crates/${crate}/${version}` },
        [...html.matchAll(/<pre>(.*?)<\/pre>/gs)].map(([, pre]) => text(pre)),
      );
    }
  }
}

const unused = exceptions.filter((e) => !usedExceptions.has(e));
if (unused.length > 0) throw new Error(`release/licenses.mjs has exceptions that nothing needs: ${unused.map((e) => e.reason)}`);

// Many share a text word for word, so each is there once, with a number.
const sorted = [...packages.values()].sort((a, b) => compare(a.name.toLowerCase(), b.name.toLowerCase()) || compare(a.version, b.version));
const numbers = new Map();
const lines = [];
for (const [kind, title] of [
  ["Go", "In the program ticketer"],
  ["npm", "In the web UI, which is inside the program"],
  ["Rust", "In the desktop app"],
  ["Rust library", "In the desktop app, from Rust itself"],
]) {
  const members = sorted.filter((p) => p.kind === kind);
  if (members.length === 0) throw new Error(`found nothing for: ${title}`);
  lines.push("", title, "-".repeat(title.length), "");
  for (const { name, version, licence, source, reason, texts } of members) {
    const refs = [...new Set(texts)].map((text) => {
      if (!numbers.has(text)) numbers.set(text, numbers.size + 1);
      return `[${numbers.get(text)}]`;
    });
    lines.push(`${name} ${version}${licence ? `, ${licence}` : ""}`, `    ${source}`, `    Texts: ${refs.join(" ")}`);
    if (reason) lines.push(`    Note: ${reason}`);
  }
}

const rule = "=".repeat(78);
console.log(`Software of others in Ticketer
==============================

Ticketer contains the software listed here, unchanged unless it says so. Some of it
is only in the app for one system. The numbers are those of the licences and
notices below. The source code is at the address given with each; for what is under
the Mozilla Public License 2.0, "MPL-2.0", you have a right to it under that
licence. Where it says OR, the licence is the one you prefer.

This file is about the software of others only, not about Ticketer's own.
${lines.join("\n")}
`);
for (const [text, number] of numbers) console.log(`${rule}\n[${number}]\n${rule}\n\n${text}\n`);
