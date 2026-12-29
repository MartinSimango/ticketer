import * as React from "react";
import { Dialog as BaseDialog } from "@base-ui/react/dialog";
import { X } from "lucide-react";
import { motion, AnimatePresence, useReducedMotion } from "motion/react";
import { cn } from "@/lib/utils";
import { springSheet } from "@/lib/motion";

/** Keeps the focus inside while open, and gives it back when closed. */
export function Dialog({
  open,
  onClose,
  title,
  children,
  className,
}: {
  open: boolean;
  onClose: () => void;
  title: string;
  children: React.ReactNode;
  className?: string;
}) {
  const reduceMotion = useReducedMotion();
  const content = React.useRef<HTMLDivElement>(null);

  return (
    <BaseDialog.Root
      open={open}
      onOpenChange={(next) => {
        if (!next) onClose();
      }}
    >
      <AnimatePresence>
        {open && (
          <BaseDialog.Portal keepMounted>
            <div className="fixed inset-0 z-50 flex items-center justify-center p-4">
              {/* Dimming scrim — fades the background back without blocking flow */}
              <BaseDialog.Backdrop
                render={
                  <motion.div
                    className="absolute inset-0 bg-slate-900/40 backdrop-blur-sm"
                    initial={{ opacity: 0 }}
                    animate={{ opacity: 1 }}
                    exit={{ opacity: 0 }}
                    transition={{ duration: 0.2, ease: "easeOut" }}
                  />
                }
              />
              {/* The surface materializes: blur + scale together, mirrored on exit */}
              <BaseDialog.Popup
                // The first control of the content, not the close button.
                initialFocus={() =>
                  content.current?.querySelector<HTMLElement>(
                    "input, select, textarea, button"
                  )
                }
                render={
                  <motion.div
                    initial={
                      reduceMotion
                        ? { opacity: 0 }
                        : { opacity: 0, scale: 0.94, y: 8 }
                    }
                    animate={
                      reduceMotion
                        ? { opacity: 1 }
                        : { opacity: 1, scale: 1, y: 0 }
                    }
                    exit={
                      reduceMotion
                        ? { opacity: 0 }
                        : { opacity: 0, scale: 0.94, y: 8 }
                    }
                    transition={reduceMotion ? { duration: 0.2 } : springSheet}
                  />
                }
                className={cn(
                  "relative z-10 w-full max-w-md rounded-2xl border border-border bg-surface p-6 shadow-xl",
                  className
                )}
              >
                <div className="mb-4 flex items-center justify-between">
                  <BaseDialog.Title className="text-lg font-semibold text-foreground">
                    {title}
                  </BaseDialog.Title>
                  <BaseDialog.Close
                    aria-label="Close"
                    className="rounded-lg p-1 text-muted transition-colors hover:bg-brand-50 hover:text-brand-700"
                  >
                    <X size={18} />
                  </BaseDialog.Close>
                </div>
                <div ref={content}>{children}</div>
              </BaseDialog.Popup>
            </div>
          </BaseDialog.Portal>
        )}
      </AnimatePresence>
    </BaseDialog.Root>
  );
}
