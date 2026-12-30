import * as React from "react";
import { ErrorText } from "@/components/message";
import {
  Dialog,
  DialogFooter,
  DialogHeader,
  DialogPanel,
  DialogPopup,
  DialogTitle,
} from "@/components/ui/dialog";

/** Keeps the focus inside while open, and gives it back when closed. */
export function FormDialog({
  open,
  onClose,
  title,
  onSubmit,
  error,
  footer,
  className,
  children,
}: {
  open: boolean;
  onClose: () => void;
  title: string;
  /** Without it, the content has forms of its own. */
  onSubmit?: (e: React.FormEvent) => void;
  error?: string;
  footer?: React.ReactNode;
  className?: string;
  children: React.ReactNode;
}) {
  const popup = React.useRef<HTMLDivElement>(null);
  const content = (
    <>
      <DialogHeader>
        <DialogTitle>{title}</DialogTitle>
      </DialogHeader>
      <DialogPanel className="grid gap-4">{children}</DialogPanel>
      {error && (
        <div className="px-6 pt-2 pb-4">
          <ErrorText>{error}</ErrorText>
        </div>
      )}
      {footer && <DialogFooter>{footer}</DialogFooter>}
    </>
  );
  return (
    <Dialog
      open={open}
      onOpenChange={(next) => {
        if (!next) onClose();
      }}
    >
      <DialogPopup
        ref={popup}
        className={className}
        // The first control, unless that opens a phone's keyboard.
        initialFocus={(how) =>
          how === "touch" ||
          popup.current?.querySelector<HTMLElement>(
            "input:not([aria-hidden]), textarea, button"
          )
        }
      >
        {onSubmit ? (
          <form onSubmit={onSubmit} className="contents">
            {content}
          </form>
        ) : (
          content
        )}
      </DialogPopup>
    </Dialog>
  );
}
