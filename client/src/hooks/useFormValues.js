import { useCallback, useState } from "react";

/** Values of a form and whether they differ from what it opened with. */
export function useFormValues(initial) {
  const [opened] = useState(initial);
  const [values, setValues] = useState(initial);
  const setValue = useCallback(
    (field, value) => setValues((current) => ({ ...current, [field]: value })),
    []
  );
  const bind = (field) => ({
    value: values[field],
    onChange: (event) => setValue(field, event.target.value),
  });
  const isDirty = Object.keys(values).some((key) => values[key] !== opened[key]);
  return { values, setValue, bind, isDirty };
}
