import * as React from "react";
import { CircleAlert } from "lucide-react";
import { Button } from "@/components/ui/button";
import {
  Empty,
  EmptyContent,
  EmptyDescription,
  EmptyHeader,
  EmptyMedia,
  EmptyTitle,
} from "@/components/ui/empty";
import { SidebarTrigger } from "@/components/ui/sidebar";

/** A message instead of a page. */
export function Message({
  title,
  action,
  children,
}: {
  title: string;
  action?: React.ReactNode;
  children: React.ReactNode;
}) {
  return (
    <main className="relative flex h-full min-h-dvh">
      <SidebarTrigger className="absolute top-3 left-3 sm:left-4" />
      <Empty>
        <EmptyHeader>
          <EmptyTitle render={<h1 />}>{title}</EmptyTitle>
          {children}
        </EmptyHeader>
        {action && <EmptyContent>{action}</EmptyContent>}
      </Empty>
    </main>
  );
}

export function ErrorMessage({
  message,
  onRetry,
}: {
  message: string;
  onRetry: () => void;
}) {
  return (
    <Message
      title="Something went wrong"
      action={<Button onClick={onRetry}>Try again</Button>}
    >
      <EmptyDescription role="alert">{message}</EmptyDescription>
    </Message>
  );
}

/** Says that a page has nothing to show yet. */
export function NothingHere({
  icon,
  title,
  children,
}: {
  icon: React.ReactNode;
  title: string;
  children?: React.ReactNode;
}) {
  return (
    <Empty>
      <EmptyHeader>
        <EmptyMedia variant="icon">{icon}</EmptyMedia>
        <EmptyTitle render={<h2 />} className="text-base">
          {title}
        </EmptyTitle>
        {children && <EmptyDescription>{children}</EmptyDescription>}
      </EmptyHeader>
    </Empty>
  );
}

/** Why something couldn't be done, next to where it was tried. */
export function ErrorText({ children }: { children: React.ReactNode }) {
  return (
    <div
      role="alert"
      className="flex items-start gap-2 rounded-lg bg-destructive/8 px-3 py-2 text-destructive-foreground text-sm"
    >
      <CircleAlert aria-hidden className="mt-0.5 size-4 shrink-0" />
      <span className="wrap-anywhere min-w-0">{children}</span>
    </div>
  );
}
