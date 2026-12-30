// Shows the screens that src/flow.rs decides on. It decides nothing itself.
"use strict";

const { invoke } = window.__TAURI_INTERNALS__;
const $ = (id) => document.getElementById(id);
const mac = navigator.userAgent.includes("Macintosh");

const starting = { title: "Starting Ticketer…", busy: true };

const words = {
  connecting: () => ({ title: "Opening Ticketer…", busy: true }),
  stopped: ({ lost }) => ({
    title: lost ? "Ticketer has stopped" : "Ticketer isn't running",
    text: lost
      ? "It stopped while you were using it. Your tickets are safe."
      : "It keeps your tickets, and runs in the background. It stays on when you close this window.",
    buttons: [["Start Ticketer", "start"]],
  }),
  not_answering: ({ log_path }) => ({
    title: "Waiting for Ticketer…",
    text: "It is running, but doesn't answer yet.",
    log: log_path,
    buttons: [["Restart Ticketer", "restart"]],
  }),
  misplaced: () =>
    mac
      ? {
          title: "Move Ticketer to your Applications folder",
          text: "It can't run in the background from here. Quit it, drag it to Applications, and open it from there.",
        }
      : {
          title: "Ticketer is in a temporary folder",
          text: "It can't run in the background from here. Quit it, install it, and open the installed one.",
        },
  outdated: ({ versions, restarted, program }) =>
    restarted
      ? {
          title: "Still another version",
          text:
            `Ticketer restarted as ${versions.running}, not as this app's ${versions.bundled}, because another copy of it ` +
            (mac
              ? "starts at login. To use this app's copy, run this in a terminal:"
              : "started it. To use this app's copy, stop the other one, and then run this in a terminal:"),
          details: `"${program}" daemon ${mac ? "install" : "start"}`,
          buttons: [["Continue", "keep", { versions }]],
        }
      : {
          title: "Another version is running",
          text: `The running Ticketer is ${versions.running}. This app comes with ${versions.bundled}. A restart takes a moment, and also affects agents that are using it.`,
          buttons: [
            [`Restart with ${versions.bundled}`, "restart"],
            [`Keep ${versions.running}`, "keep", { versions }],
          ],
        },
  failed: ({ reason }) => ({
    title: "Ticketer couldn't start",
    details: reason,
    buttons: [["Retry", "start"]],
  }),
};

let shown = "";
let busy = false;

function show(view) {
  if (JSON.stringify(view) === shown) return; // keep the focus and selection
  shown = JSON.stringify(view);
  $("title").textContent = view.title;
  $("text").textContent = view.text ?? "";
  $("details").textContent = view.details ?? "";
  $("details").hidden = !view.details;
  $("log-path").textContent = view.log ?? "";
  $("log").hidden = !view.log;
  $("spinner").hidden = !view.busy;
  $("buttons").replaceChildren(
    ...(view.buttons ?? []).map(([label, command, args], i) => {
      const button = document.createElement("button");
      button.textContent = label;
      button.className = i === 0 ? "primary" : "";
      button.onclick = () => {
        if (command !== "keep") show(starting);
        run(command, args);
      };
      return button;
    }),
  );
  $("buttons").firstChild?.focus();
}

async function run(command, args) {
  busy = true;
  try {
    const screen = await invoke(command, args);
    show(words[screen.name](screen));
  } catch (error) {
    show(words.failed({ reason: String(error) }));
  }
  busy = false;
}

show({ title: "Looking for Ticketer…", busy: true });
run("check");
setInterval(() => busy || run("check"), 2000);
