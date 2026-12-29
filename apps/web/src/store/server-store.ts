import { useSyncExternalStore } from "react";
import { ApiError, errorMessage } from "@/api/client";

export type Snapshot<D> =
  | { status: "loading" }
  | {
      status: "failed";
      code: string;
      message: string;
      /** What it was, if it was deleted while the page had it. */
      last: D | null;
    }
  | {
      status: "ready";
      data: D;
      /** A background save or refresh that failed, until dismissed. */
      notice: string | null;
    };

/**
 * One piece of server state and the only copy of it in the page. Components
 * read it with useStore and change it through a subclass's methods.
 *
 * Requests run one at a time, in order, so a slow refresh can't overwrite a
 * newer save and quick moves reach the server in the order they were made.
 * Optimistic changes are kept apart from the server's data and laid over it, so
 * dropping one that failed restores exactly what the server has.
 */
export abstract class ServerStore<D> {
  private data: D | null = null;
  private last: D | null = null;
  private loadError: ApiError | null = null;
  private saveError: string | null = null;
  private refreshError: string | null = null;
  private optimistic: ((data: D) => D)[] = [];

  private queue: Promise<unknown> = Promise.resolve();
  private waitingRefresh: Promise<void> | null = null;

  private snapshot: Snapshot<D> = { status: "loading" };
  private listeners = new Set<() => void>();

  /** Reads everything from the server. */
  protected abstract load(): Promise<D>;

  subscribe = (listener: () => void) => {
    this.listeners.add(listener);
    return () => void this.listeners.delete(listener);
  };

  getSnapshot = () => this.snapshot;

  /** Whether a component shows it. */
  get inUse() {
    return this.listeners.size > 0;
  }

  /** Reads the server's state again. Calls made while one waits share it. */
  refresh(): Promise<void> {
    this.waitingRefresh ??= this.enqueue(async () => {
      this.waitingRefresh = null;
      try {
        this.data = await this.load();
        this.loadError = this.refreshError = null;
      } catch (err) {
        const error =
          err instanceof ApiError
            ? err
            : new ApiError("unknown", errorMessage(err));
        if (this.data !== null && error.code !== "not_found") {
          this.refreshError = `Couldn't refresh. ${error.message}`;
        } else {
          this.last = this.data ?? this.last;
          this.data = null;
          this.loadError = error;
        }
      }
      this.publish();
    });
    return this.waitingRefresh;
  }

  dismissNotice() {
    this.saveError = this.refreshError = null;
    this.publish();
  }

  /**
   * Sends a change, then applies the answer to the data. An optimistic change
   * shows at once and lasts until the answer. Throws if the request fails.
   */
  protected write<T>(
    send: () => Promise<T>,
    apply: (data: D, result: T) => D,
    optimistic?: (data: D) => D
  ): Promise<T> {
    if (optimistic) {
      this.optimistic.push(optimistic);
      this.publish();
    }
    return this.enqueue(async () => {
      try {
        const result = await send();
        if (this.data !== null) this.data = apply(this.data, result);
        this.saveError = null;
        return result;
      } catch (err) {
        // The server refused, so what the page shows may be out of date.
        if (err instanceof ApiError && err.code !== "unreachable") {
          void this.refresh();
        }
        throw err;
      } finally {
        this.optimistic = this.optimistic.filter((o) => o !== optimistic);
        this.publish();
      }
    });
  }

  /** Reports a failed save that has no form to show it in. */
  protected reportSaveError(message: string) {
    this.saveError = message;
    this.publish();
  }

  private enqueue<T>(job: () => Promise<T>): Promise<T> {
    const run = this.queue.then(job);
    this.queue = run.catch(() => {});
    return run;
  }

  private publish() {
    if (this.data !== null) {
      this.snapshot = {
        status: "ready",
        data: this.optimistic.reduce<D>((data, change) => change(data), this.data),
        notice: this.saveError ?? this.refreshError,
      };
    } else if (this.loadError) {
      const { code, message } = this.loadError;
      this.snapshot = { status: "failed", code, message, last: this.last };
    }
    for (const listener of this.listeners) listener();
  }
}

export function useStore<D>(store: ServerStore<D>): Snapshot<D> {
  return useSyncExternalStore(store.subscribe, store.getSnapshot);
}
