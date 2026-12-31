/**
 * Open forms with unsaved changes, so leaving the page can ask first.
 * Each entry is the function that closes its form without saving.
 */
const forms = new Set();

export function registerUnsavedForm(discard) {
  forms.add(discard);
  return () => forms.delete(discard);
}

export const hasUnsavedForms = () => forms.size > 0;

export function discardUnsavedForms() {
  [...forms].forEach((discard) => discard());
  forms.clear();
}
