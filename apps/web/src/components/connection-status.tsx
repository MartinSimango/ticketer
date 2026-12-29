import * as React from "react";
import { connection } from "@/store/live";

const patience = 3000;

/** Says that live updates have stopped, unless they are back in a moment. */
export function ConnectionStatus() {
  const connected = React.useSyncExternalStore(
    connection.subscribe,
    connection.getSnapshot
  );
  return connected ? null : <Reconnecting />;
}

function Reconnecting() {
  const [late, setLate] = React.useState(false);
  React.useEffect(() => {
    const timer = setTimeout(() => setLate(true), patience);
    return () => clearTimeout(timer);
  }, []);
  if (!late) return null;
  return (
    <p
      role="status"
      title="Can't reach Ticketer. Changes made elsewhere will show once it is back."
      className="flex items-center gap-2 px-4 py-2 text-xs text-muted"
    >
      <span className="h-1.5 w-1.5 rounded-full bg-amber-500" />
      Reconnecting…
    </p>
  );
}
