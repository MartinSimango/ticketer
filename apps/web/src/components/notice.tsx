import { CircleAlert, X } from "lucide-react";
import { AnimatePresence, motion } from "motion/react";
import { IconButton } from "@/components/ui/icon-button";
import { springSnappy } from "@/lib/motion";

/** Says that something in the background failed, until dismissed. */
export function Notice({
  message,
  onDismiss,
}: {
  message: string | null;
  onDismiss: () => void;
}) {
  return (
    <AnimatePresence>
      {message && (
        <motion.div
          role="alert"
          initial={{ opacity: 0 }}
          animate={{ opacity: 1 }}
          exit={{ opacity: 0 }}
          transition={springSnappy}
          className="fixed right-4 bottom-4 left-4 z-40 flex items-start gap-3 rounded-xl border bg-popover p-3 text-popover-foreground text-sm shadow-lg/5 sm:left-auto sm:max-w-sm"
        >
          <CircleAlert
            aria-hidden
            className="mt-0.5 size-4 shrink-0 text-destructive-foreground"
          />
          <p className="wrap-anywhere min-w-0 flex-1">{message}</p>
          <IconButton
            label="Dismiss"
            size="icon-xs"
            className="-my-0.5"
            onClick={onDismiss}
          >
            <X />
          </IconButton>
        </motion.div>
      )}
    </AnimatePresence>
  );
}
