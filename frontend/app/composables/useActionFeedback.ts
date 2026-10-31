/** Show success briefly, then restore the original action. */
export function useActionFeedback() {
  const completed = ref("");
  let timer: ReturnType<typeof setTimeout> | undefined;
  function reset() {
    clearTimeout(timer);
    completed.value = "";
  }
  function complete(action: string) {
    reset();
    completed.value = action;
    timer = setTimeout(() => { completed.value = ""; }, 2000);
  }
  onBeforeUnmount(reset);
  return { completed, complete, reset };
}
