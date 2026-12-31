import React, { useEffect } from "react";
import { useBlocker } from "react-router-dom";
import { discardUnsavedForms, hasUnsavedForms } from "../../utils/unsavedForms";
import DiscardDialog from "./DiscardDialog";

/** Asks before a page change or a closed tab throws away a half-filled form. */
export default function LeaveGuard() {
  const blocker = useBlocker(hasUnsavedForms);

  useEffect(() => {
    const onBeforeUnload = (event) => {
      if (hasUnsavedForms()) event.preventDefault();
    };
    window.addEventListener("beforeunload", onBeforeUnload);
    return () => window.removeEventListener("beforeunload", onBeforeUnload);
  }, []);

  return (
    <DiscardDialog
      isOpen={blocker.state === "blocked"}
      onKeepEditing={() => blocker.reset?.()}
      onDiscard={() => {
        discardUnsavedForms();
        blocker.proceed?.();
      }}
    />
  );
}
