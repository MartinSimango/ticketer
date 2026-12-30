import type * as React from "react";
import { SidebarTrigger } from "@/components/ui/sidebar";
import { cn } from "@/lib/utils";

/** A page: a bar with its name and actions, and what scrolls below it. */
export function Page({
  title,
  subtitle,
  actions,
  className,
  children,
}: {
  title: React.ReactNode;
  subtitle?: React.ReactNode;
  actions?: React.ReactNode;
  className?: string;
  children: React.ReactNode;
}) {
  return (
    <div className="flex h-full flex-col">
      <header className="flex min-h-14 shrink-0 items-center gap-2 border-b px-3 py-2 sm:px-4">
        <SidebarTrigger />
        <div className="min-w-0 flex-1">
          <h1 className="truncate font-semibold text-sm">{title}</h1>
          {subtitle && (
            <p className="truncate text-muted-foreground text-xs">{subtitle}</p>
          )}
        </div>
        {actions}
      </header>
      <main className={cn("min-h-0 flex-1 overflow-auto p-4", className)}>
        {children}
      </main>
    </div>
  );
}
