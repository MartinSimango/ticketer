import type { components } from "@/api/schema.gen";
import { refreshShownProjects, refreshWorkingProjects } from "./project";
import { projectsStore } from "./projects";
import { questionsStore } from "./questions";

type Event = components["schemas"]["Event"];

/** What the tab with the connection tells the other tabs. */
type Message =
  | { type: "connected" } // so anything may have changed
  | { type: "disconnected" }
  | { type: "changed"; change: Event["type"]; project?: string };

const name = "ticketer-events";
const retryDelay = 1000;
/** How often the tokens of agents at work are read, as those give no events. */
const recountEvery = 10_000;

/**
 * Keeps the stores up to date with what others change, until the returned
 * function is called.
 *
 * Browsers allow 6 connections to a server, for all tabs together, and an
 * event stream takes one for good. So only one tab connects, the one that has
 * the lock, and passes on what it hears. Hidden tabs don't take part: browsers
 * may freeze them. They refresh when they are shown again.
 */
export function followEvents(): () => void {
  let leave: (() => void) | undefined;
  function update() {
    if (document.visibilityState === "visible") {
      leave ??= join();
    } else {
      leave?.();
      leave = undefined;
    }
  }
  document.addEventListener("visibilitychange", update);
  update();
  const recount = setInterval(() => {
    if (leave && connected) refreshWorkingProjects();
  }, recountEvery);
  return () => {
    clearInterval(recount);
    document.removeEventListener("visibilitychange", update);
    leave?.();
  };
}

function join(): () => void {
  const channel = new BroadcastChannel(name);
  channel.onmessage = (e: MessageEvent<Message>) => receive(e.data);
  const left = new AbortController();
  navigator.locks
    .request(name, { signal: left.signal }, async () => {
      if (left.signal.aborted) return;
      const disconnect = connect((message) => {
        receive(message);
        channel.postMessage(message);
      });
      await new Promise((resolve) =>
        left.signal.addEventListener("abort", resolve)
      );
      disconnect();
    })
    .catch(() => {}); // it left before its turn came

  // Another tab may have the connection already, and won't say so.
  receive({ type: "connected" });
  return () => {
    left.abort();
    channel.close();
  };
}

/** Connects to the daemon, again and again if it has to. */
function connect(send: (message: Message) => void): () => void {
  let source: EventSource;
  let retry: ReturnType<typeof setTimeout> | undefined;
  function open() {
    source = new EventSource("/api/v1/events/stream");
    source.onopen = () => send({ type: "connected" });
    source.onmessage = (e: MessageEvent<string>) => {
      const { type: change, project } = JSON.parse(e.data) as Event;
      send({ type: "changed", change, project });
    };
    // EventSource can reconnect by itself, but not after every error. And as
    // everything is refreshed then, there is no need to be sent what we missed.
    source.onerror = () => {
      source.close();
      send({ type: "disconnected" });
      retry = setTimeout(open, retryDelay);
    };
  }
  open();
  return () => {
    clearTimeout(retry);
    source.close();
  };
}

/**
 * Reads what changed again, instead of applying the event: refreshes can't
 * overtake a save or undo one, and many events at once share one.
 */
function receive(message: Message) {
  setConnected(message.type !== "disconnected");
  if (message.type === "connected") {
    void projectsStore.refresh();
    void questionsStore.refresh();
    refreshShownProjects();
  } else if (message.type === "changed") {
    if (message.change.startsWith("project.")) void projectsStore.refresh();
    // Questions go with their ticket, and show its title.
    if (/^(questions|spec)\.|^(ticket|project)\.(updated|deleted)$/.test(message.change)) {
      void questionsStore.refresh();
    }
    refreshShownProjects(message.project);
  }
}

let connected = true;
const listeners = new Set<() => void>();

function setConnected(value: boolean) {
  if (value === connected) return;
  connected = value;
  for (const listener of listeners) listener();
}

/** Whether changes by others arrive, for useSyncExternalStore. */
export const connection = {
  subscribe(listener: () => void) {
    listeners.add(listener);
    return () => void listeners.delete(listener);
  },
  getSnapshot: () => connected,
};
