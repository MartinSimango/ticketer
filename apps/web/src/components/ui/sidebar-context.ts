import * as React from "react";

export interface SidebarState {
  /** The window is too narrow for it, so it is a sheet over the page. */
  isMobile: boolean;
  open: boolean;
  setOpen: (open: boolean) => void;
}

export const SidebarContext = React.createContext<SidebarState | null>(null);

/** Null for a page without a sidebar. */
export function useSidebar() {
  return React.useContext(SidebarContext);
}
