// Prints the version that the commit checked out here gets if it is released,
// or nothing if it has no change worth a release. Writes the release notes to
// the file given, if any.
//
// semantic-release decides, by .releaserc.yaml. Even in a dry run it wants to
// push to the repository. So it gets a copy, in which this commit is main: that
// needs no permission, works on any branch, and can't change anything.
import { execFileSync } from "node:child_process";
import { copyFileSync, mkdtempSync, rmSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { fileURLToPath } from "node:url";
import semanticRelease from "semantic-release";

const repository = "https://github.com/MartinSimango/ticketer.git";
const root = fileURLToPath(new URL("..", import.meta.url));
const dir = mkdtempSync(join(tmpdir(), "ticketer-release-"));
const origin = join(dir, "origin.git");
const work = join(dir, "work");

// Without the settings and variables of this computer or of the CI job.
const env = {
  PATH: process.env.PATH,
  HOME: dir,
  GIT_CONFIG_GLOBAL: "/dev/null",
  GIT_CONFIG_NOSYSTEM: "1",
  GIT_CONFIG_COUNT: "1",
  GIT_CONFIG_KEY_0: `url.file://${origin}.insteadOf`,
  GIT_CONFIG_VALUE_0: repository,
};
const git = (...args) => execFileSync("git", args, { env, encoding: "utf8" }).trim();

try {
  const commit = git("-C", root, "rev-parse", "HEAD");
  git("clone", "--quiet", "--bare", root, origin);
  git("-C", origin, "update-ref", "refs/heads/main", commit);
  git("-C", origin, "symbolic-ref", "HEAD", "refs/heads/main");
  git("clone", "--quiet", origin, work);
  copyFileSync(join(root, ".releaserc.yaml"), join(work, ".releaserc.yaml"));

  const result = await semanticRelease(
    { dryRun: true, ci: false },
    { cwd: work, env, stdout: process.stderr, stderr: process.stderr },
  );
  if (result) {
    const { version, notes } = result.nextRelease;
    // Only the user decides when it is time for 1.0.0. Then this goes too.
    if (!version.startsWith("0.")) throw new Error(`${version} isn't a 0.x version, and only those are released for now`);
    // A trailer after a BREAKING CHANGE counts as part of its text.
    const changes = notes.replace(/^Co-Authored-By: .*\n+/gim, "").trim();
    if (process.argv[2]) writeFileSync(process.argv[2], `${changes}\n${downloads()}`);
    console.log(version);
  }
} finally {
  rmSync(dir, { recursive: true, force: true });
}

function downloads() {
  return `
### Downloads

| File | For |
|------|-----|
| \`ticketer-macos-arm64.tar.gz\` | A Mac with Apple silicon |
| \`ticketer-macos-amd64.tar.gz\` | A Mac with an Intel processor |
| \`ticketer-linux-amd64.tar.gz\` | Linux on a 64-bit PC (\`x86_64\`) |
| \`ticketer-linux-arm64.tar.gz\` | Linux on 64-bit ARM (\`aarch64\`) |
| \`ticketer-windows-amd64.zip\` | Windows 10 and 11, 64-bit |
| \`spec.yaml\` | The API of this version, to generate a client from |
| \`checksums.txt\` | SHA-256 of all of these |

[How to install](https://martinsimango.github.io/ticketer/installation).
`;
}
