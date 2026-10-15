// Wraps a table row action so a throw becomes a visible error.
//
// The framework's row-action dispatcher (`useTableRowActions.js`) is:
//
//     if (action.asyncFn) {
//       actionLoadingRowIdxSet.value.add(row.index)
//       try { await action.asyncFn(row.original) } finally { ... }
//     }
//
// There is no `catch`. An exception therefore escapes as an unhandled promise
// rejection: the spinner flickers off, no toast appears, and the operator is left
// believing the button is dead. That is the worst possible failure mode for an
// administrative action -- it looks like nothing happened, so the natural next
// step is to click it again.
//
// Wrapping every asyncFn in this makes any throw visible. It is deliberately not
// a catch-all that hides errors: it re-reports them.
export function withRowErrorToast<T>(action: (row: T) => Promise<void>) {
  return async (row: T) => {
    try {
      await action(row);
    } catch (error) {
      const message = error instanceof Error ? error.message : String(error);
      useNuxtApp().$errorToast?.("操作失败", message);
    }
  };
}
