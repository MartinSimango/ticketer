import * as React from "react";

/** A short message in the middle of the page. */
export function Message({
  title,
  children,
}: {
  title: string;
  children: React.ReactNode;
}) {
  return (
    <div className="flex h-screen items-center justify-center p-6">
      <div className="max-w-sm text-center">
        <h1 className="mb-2 text-lg font-semibold text-foreground">{title}</h1>
        {children}
      </div>
    </div>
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
    <Message title="Something went wrong">
      <p role="alert" className="mb-4 text-sm text-muted">
        {message}
      </p>
      <button
        onClick={onRetry}
        className="rounded-lg bg-brand-600 px-4 py-2 text-sm font-medium text-white transition-colors hover:bg-brand-700"
      >
        Try again
      </button>
    </Message>
  );
}
