import { X } from "lucide-react";
import { AnimatePresence, motion } from "motion/react";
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
          className="fixed bottom-6 right-6 z-40 flex max-w-sm items-start gap-3 rounded-xl border border-red-200 bg-surface px-4 py-3 text-sm text-red-600 shadow-xl"
        >
          <p className="flex-1">{message}</p>
          <button
            onClick={onDismiss}
            aria-label="Dismiss"
            className="rounded p-0.5 text-muted hover:text-foreground"
          >
            <X size={15} />
          </button>
        </motion.div>
      )}
    </AnimatePresence>
  );
}
