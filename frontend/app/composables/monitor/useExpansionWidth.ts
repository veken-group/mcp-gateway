/** Constrain expanded content to the visible table viewport, even when columns overflow. */
export function useExpansionWidth(root: Ref<HTMLElement | null>) {
  const viewport = shallowRef<HTMLElement>();
  const width = ref<number>();
  function measure() {
    if (viewport.value)
      width.value = Math.max(0, viewport.value.clientWidth - 32);
  }
  onMounted(() => {
    let parent = root.value?.parentElement;
    while (parent) {
      if (/(auto|scroll)/.test(getComputedStyle(parent).overflowX)) {
        viewport.value = parent;
        measure();
        break;
      }
      parent = parent.parentElement;
    }
  });
  // Chrome can keep a table cell's old intrinsic height when its sticky child
  // resizes (for example when CodeCollapse opens). Synchronize the cell's height
  // with the wrapper rather than waiting for a tab switch to invalidate layout.
  let sizedCell: HTMLTableCellElement | null = null;
  let originalHeight = "";
  function syncHeight() {
    const content = root.value;
    const wrapper = content?.parentElement;
    const cell = wrapper?.closest("td");
    if (!content?.isConnected || !wrapper || !cell) return;
    const height = wrapper.getBoundingClientRect().height;
    if (!height) return;
    if (sizedCell !== cell) {
      if (sizedCell) sizedCell.style.height = originalHeight;
      sizedCell = cell;
      originalHeight = cell.style.height;
    }
    const style = getComputedStyle(cell);
    const extra = [
      style.paddingTop,
      style.paddingBottom,
      style.borderTopWidth,
      style.borderBottomWidth,
    ].reduce((sum, value) => sum + (parseFloat(value) || 0), 0);
    const nextHeight = `${Math.ceil(height + extra)}px`;
    if (cell.style.height !== nextHeight) cell.style.height = nextHeight;
  }
  useResizeObserver(root, syncHeight);
  onActivated(() => {
    void nextTick(syncHeight);
  });
  onBeforeUnmount(() => {
    if (sizedCell) sizedCell.style.height = originalHeight;
  });
  useResizeObserver(viewport, measure);
  return width;
}
