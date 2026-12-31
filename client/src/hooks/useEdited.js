import { useCallback, useMemo, useState } from "react";

const CHOICES = '[role="option"], [role="switch"], [aria-pressed], [data-edits]';

/**
 * Whether the person has touched a form, for forms whose values are spread
 * over several components. Spread `editedProps` on an element around it.
 */
export function useEdited() {
  const [edited, setEdited] = useState(false);
  const resetEdited = useCallback(() => setEdited(false), []);
  const editedProps = useMemo(
    () => ({
      onChange: () => setEdited(true),
      onClick: (event) => {
        if (event.target.closest?.(CHOICES)) setEdited(true);
      },
    }),
    []
  );
  return { edited, editedProps, resetEdited };
}
