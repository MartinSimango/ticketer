/** What this browser remembers. Without storage, that is nothing. */
export function readPreference(key: string): string | null {
  try {
    return localStorage.getItem(`ticketer:${key}`);
  } catch {
    return null;
  }
}

/** Null forgets it. */
export function writePreference(key: string, value: string | null) {
  try {
    if (value === null) localStorage.removeItem(`ticketer:${key}`);
    else localStorage.setItem(`ticketer:${key}`, value);
  } catch {
    // Not remembered.
  }
}
