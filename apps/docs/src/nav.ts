import { readdirSync } from "node:fs";

// With fold, each h3 of the page is a line that opens to show its text.
export type Page = { file: string; title: string; description: string; fold?: true };

// The pages of the site, in the order of the menu. Each is a file in docs/.
export const groups: { title?: string; pages: Page[] }[] = [
  {
    pages: [
      { file: "what-is-ticketer", title: "What’s Ticketer", description: "An AI-extensible Kanban ticketing system that runs on your own computer." },
      { file: "why", title: "Why Ticketer", description: "A board you can program, and when it is the wrong choice." },
      { file: "installation", title: "Installation", description: "Get Ticketer for macOS, Windows and Linux." },
      { file: "quick-start", title: "Quick Start", description: "Make a board, connect an agent and add a rule." },
      { file: "architecture", title: "How It Works", description: "How the web UI, the apps, the terminal and your agents talk to the daemon." },
    ],
  },
  {
    title: "Use It",
    pages: [
      { file: "web-ui", title: "Web UI", description: "The board in your browser." },
      { file: "terminal-ui", title: "Terminal UI", description: "The board in the terminal, and its keys." },
      { file: "daemon", title: "The Daemon", description: "Start, stop and restart Ticketer, and start it at login." },
    ],
  },
  {
    title: "AI Agents",
    pages: [
      { file: "agents", title: "Connect an Agent", description: "Let Claude Code, opencode, Codex, Copilot and others work on your tickets." },
      { file: "sources", title: "Sources", description: "Say where a project’s code is, so that agents know where to work." },
      { file: "refine", title: "Refine Tickets", description: "Let an agent read the code, ask what is unclear and propose a spec." },
      { file: "start-agent", title: "Start an Agent from a Ticket", description: "Move a ticket to In Progress, and a coding agent works on it." },
      { file: "tokens", title: "Tokens", description: "See how many tokens your agents use, by ticket and project." },
      { file: "questions", title: "Questions", description: "Answer what agents ask about tickets, and approve the specs they propose." },
      { file: "mcp-tools", title: "MCP Tools", description: "The tools that agents get, with their arguments." },
    ],
  },
  {
    title: "Guides",
    pages: [
      { file: "first-automation", title: "Your First Automation", description: "Write a rule, watch it work, and break it on purpose." },
      { file: "first-plugin", title: "Your First Plugin", description: "Write a Lua plugin step by step, without knowing Lua." },
    ],
  },
  {
    title: "Extend",
    pages: [
      { file: "automations", title: "Automation Rules", description: "When something happens, run an action." },
      { file: "lua", title: "Lua Plugins", description: "Write a plugin, allow it, and know its limits." },
      { file: "webhooks", title: "Webhooks", description: "Tell other programs what changed." },
    ],
  },
  {
    title: "Reference",
    pages: [
      { file: "cli", title: "CLI Commands", description: "Every command of ticketer, with its flags and examples.", fold: true },
      { file: "lua-api", title: "Lua API", description: "The functions, events and Lua that plugins have." },
      { file: "http-api", title: "HTTP API", description: "Use Ticketer from any program." },
      { file: "live-events", title: "Live Events", description: "Follow changes as they happen." },
      { file: "settings", title: "Settings and Data", description: "Where Ticketer keeps things, and what you can set." },
    ],
  },
];

export const pages = groups.flatMap((g) => g.pages);

// Files in docs/ that aren't on the site.
const leftOut = ["migrate"];

export const docs = "../../docs"; // from apps/docs, where pnpm runs
const files = readdirSync(docs).filter((f) => f.endsWith(".md")).map((f) => f.slice(0, -3));
for (const file of files) {
  if (!leftOut.includes(file) && !pages.some((p) => p.file === file)) throw new Error(`docs/${file}.md is neither in the menu nor left out: see src/nav.ts`);
}

export const base = import.meta.env.BASE_URL.replace(/\/$/, "");
export const repository = "https://github.com/MartinSimango/ticketer";

// The first page is the site's home.
export const url = (p: Page) => (p === pages[0] ? `${base}/` : `${base}/${p.file}`);
