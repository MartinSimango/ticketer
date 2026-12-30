import { mergeProps } from "@base-ui/react/merge-props";
import { useRender } from "@base-ui/react/use-render";
import { PanelLeftIcon } from "lucide-react";
import * as React from "react";
import { IconButton } from "@/components/ui/icon-button";
import { ScrollArea } from "@/components/ui/scroll-area";
import { Sheet, SheetPopup, SheetTitle } from "@/components/ui/sheet";
import { SidebarContext, useSidebar } from "@/components/ui/sidebar-context";
import { readPreference, writePreference } from "@/lib/preferences";
import { useMediaQuery } from "@/lib/use-media-query";
import { cn } from "@/lib/utils";

// coss ui's sidebar, less what Ticketer has no use for.

export function SidebarProvider({ children }: { children: React.ReactNode }) {
  const isMobile = useMediaQuery("max-md");
  const [openMobile, setOpenMobile] = React.useState(false);
  const [openDesktop, setOpenDesktop] = React.useState(
    () => readPreference("sidebar") !== "closed"
  );
  const state = React.useMemo(
    () => ({
      isMobile,
      open: isMobile ? openMobile : openDesktop,
      setOpen: isMobile
        ? setOpenMobile
        : (open: boolean) => {
            setOpenDesktop(open);
            writePreference("sidebar", open ? null : "closed");
          },
    }),
    [isMobile, openMobile, openDesktop]
  );
  return (
    <SidebarContext value={state}>
      <div className="flex h-dvh w-full overflow-hidden">{children}</div>
    </SidebarContext>
  );
}

export function Sidebar({ children }: { children: React.ReactNode }) {
  const sidebar = useSidebar();
  if (!sidebar) return null;

  if (sidebar.isMobile) {
    return (
      <Sheet onOpenChange={sidebar.setOpen} open={sidebar.open}>
        <SheetPopup
          className="w-72 bg-sidebar text-sidebar-foreground"
          side="left"
        >
          <SheetTitle className="sr-only">Menu</SheetTitle>
          {children}
        </SheetPopup>
      </Sheet>
    );
  }

  return (
    <aside
      aria-label="Sidebar"
      className={cn(
        "shrink-0 overflow-hidden bg-sidebar text-sidebar-foreground transition-[width,visibility] duration-200 ease-out motion-reduce:transition-none",
        sidebar.open ? "w-64" : "invisible w-0"
      )}
    >
      <div className="flex h-full w-64 flex-col border-sidebar-border border-r">
        {children}
      </div>
    </aside>
  );
}

/** Shows and hides the sidebar. Nothing on a page without one. */
export function SidebarTrigger({ className }: { className?: string }) {
  const sidebar = useSidebar();
  if (!sidebar) return null;
  return (
    <IconButton
      aria-expanded={sidebar.open}
      className={className}
      label={sidebar.open ? "Hide the sidebar" : "Show the sidebar"}
      onClick={() => sidebar.setOpen(!sidebar.open)}
    >
      <PanelLeftIcon />
    </IconButton>
  );
}

export function SidebarContent(props: React.ComponentProps<"nav">) {
  return (
    <ScrollArea className="min-h-0 flex-1" overscrollContain scrollFade>
      <nav {...props} />
    </ScrollArea>
  );
}

export function SidebarMenu({
  className,
  ...props
}: React.ComponentProps<"ul">) {
  return (
    <ul
      className={cn("flex w-full min-w-0 flex-col gap-0.5", className)}
      {...props}
    />
  );
}

export function SidebarMenuItem({
  className,
  ...props
}: React.ComponentProps<"li">) {
  return (
    <li className={cn("group/menu-item relative", className)} {...props} />
  );
}

export function SidebarMenuButton({
  isActive = false,
  className,
  render,
  ...props
}: useRender.ComponentProps<"button"> & { isActive?: boolean }) {
  const defaultProps = {
    className: cn(
      "flex h-9 w-full min-w-0 items-center gap-2 rounded-lg px-2 text-left text-sidebar-foreground text-sm outline-none ring-sidebar-ring transition-colors hover:bg-sidebar-accent hover:text-sidebar-accent-foreground focus-visible:ring-2 data-[active=true]:bg-primary/8 data-[active=true]:font-medium data-[active=true]:text-primary-text sm:h-8 dark:data-[active=true]:bg-primary/20 pointer-coarse:h-11 [&>svg:not([class*='size-'])]:size-4 [&>svg]:shrink-0",
      className
    ),
    "data-active": isActive,
  };
  return useRender({
    defaultTagName: "button",
    props: mergeProps<"button">(defaultProps, props),
    render,
  });
}

/** The pages of the project above it. */
export function SidebarMenuSub({
  className,
  ...props
}: React.ComponentProps<"ul">) {
  return (
    <ul
      className={cn(
        "my-0.5 ml-5 flex min-w-0 flex-col gap-0.5 border-sidebar-border border-l pl-2.5",
        className
      )}
      {...props}
    />
  );
}
