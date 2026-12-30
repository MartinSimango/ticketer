import * as React from "react";
import { readPreference, writePreference } from "./preferences";

export type Theme = "system" | "light" | "dark";

const key = "theme";

function read(): Theme {
  const theme = readPreference(key);
  return theme === "light" || theme === "dark" ? theme : "system";
}

function subscribe(onChange: () => void) {
  addEventListener("storage", onChange);
  return () => removeEventListener("storage", onChange);
}

/** This browser's choice of light or dark. public/theme.js applies it. */
export function useTheme(): [Theme, (theme: Theme) => void] {
  return [React.useSyncExternalStore(subscribe, read), setTheme];
}

function setTheme(theme: Theme) {
  writePreference(key, theme === "system" ? null : theme);
  // Browsers only tell the other tabs.
  dispatchEvent(new StorageEvent("storage"));
}
