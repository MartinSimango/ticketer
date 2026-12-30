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
      className="flex items-center gap-2 px-2 py-1.5 text-xs"
    >
      <span aria-hidden className="size-1.5 rounded-full bg-warning" />
      Reconnecting…
    </p>
  );
}
