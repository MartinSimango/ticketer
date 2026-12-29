import * as React from "react";
import { ErrorMessage } from "@/components/message";
import { SettingsForm } from "@/components/settings-form";
import { useStore } from "@/store/server-store";
import { SettingsStore } from "@/store/settings";

export function SettingsPage() {
  const [store] = React.useState(() => new SettingsStore());
  const state = useStore(store);
  React.useEffect(() => void store.refresh(), [store]);

  if (state.status === "loading") return null;
  if (state.status === "failed") {
    return (
      <ErrorMessage message={state.message} onRetry={() => store.refresh()} />
    );
  }
  return <SettingsForm settings={state.data} store={store} />;
}
