import type { SelectMenuItem } from "@nuxt/ui";
import type { MCPServer, MCPTool } from "~/types/gateway";
import type { VirtualMCP, VirtualMCPDetail } from "~/types/virtualMcp";

export function useToolTestCatalog() {
  const request = useToolTestClient();
  const servers = shallowRef<MCPServer[]>([]),
    tools = shallowRef<MCPTool[]>([]),
    virtuals = shallowRef<VirtualMCP[]>([]);
  const entry = ref(""),
    search = ref(""),
    page = ref(1),
    error = ref(""),
    busy = ref(false);
  const selected = shallowRef<MCPTool>();
  const virtual = shallowRef<VirtualMCPDetail>();
  const catalogLoading = ref(false),
    entryLoading = ref(false);
  const loading = computed(() => catalogLoading.value || entryLoading.value);
  let catalogController: AbortController | undefined;
  let entryController: AbortController | undefined;
  let disposed = false;
  onBeforeUnmount(() => {
    disposed = true;
    catalogController?.abort();
    entryController?.abort();
  });

  const entries = computed(() => [
    ...servers.value.map((value) => ({
      label: value.name,
      enabled: value.enabled,
      icon: "i-lucide-server",
      value: `server:${value.id}`,
    })),
    ...virtuals.value.map((value) => ({
      label: value.name,
      enabled: value.enabled,
      icon: "i-lucide-boxes",
      value: `virtual:${value.id}`,
    })),
  ]);
  const selectedEntry = computed(() =>
    entries.value.find((value) => value.value === entry.value),
  );
  const entryItems = computed<SelectMenuItem[][]>(() => [
    [
      { type: "label", label: "Server" },
      ...entries.value.filter((value) => value.value.startsWith("server:")),
    ],
    [
      { type: "label", label: "虚拟 MCP" },
      ...entries.value.filter((value) => value.value.startsWith("virtual:")),
    ],
  ]);
  const virtualMcpId = computed(() =>
    entry.value.startsWith("virtual:")
      ? Number(entry.value.split(":")[1])
      : undefined,
  );
  // Resolve membership once per catalog change, not once per tool on every keystroke.
  const entryTools = computed(() => {
    if (!virtualMcpId.value) {
      const id = Number(entry.value.split(":")[1]);
      return tools.value.filter((tool) => tool.serverId === id);
    }
    const sources = new Map(
      virtual.value?.sources.map((source) => [
        source.serverId,
        {
          all: source.mode === "all",
          names: new Set(source.tools.map((tool) => tool.name)),
        },
      ]),
    );
    return tools.value.filter((tool) => {
      const source = sources.get(tool.serverId);
      return source && (source.all || source.names.has(tool.name));
    });
  });
  const filtered = computed(() => {
    const query = search.value.trim().toLowerCase();
    return query
      ? entryTools.value.filter((tool) =>
          `${tool.gatewayName} ${tool.definition.description || ""}`
            .toLowerCase()
            .includes(query),
        )
      : entryTools.value;
  });
  watch(search, () => {
    page.value = 1;
  });

  async function loadEntry() {
    entryController?.abort();
    const controller = (entryController = new AbortController());
    selected.value = undefined;
    virtual.value = undefined;
    page.value = 1;
    error.value = "";
    const id = virtualMcpId.value;
    entryLoading.value = !!id;
    if (!id) return;
    try {
      const value = await request<VirtualMCPDetail>(`/virtual-mcps/${id}`, {
        signal: controller.signal,
      });
      if (!disposed && !controller.signal.aborted) virtual.value = value;
    } catch (cause) {
      if (!disposed && !controller.signal.aborted)
        error.value = (cause as Error).message;
    } finally {
      if (entryController === controller) entryLoading.value = false;
    }
  }
  watch(entry, loadEntry);

  async function refresh() {
    if (busy.value || catalogLoading.value) return;
    const controller = (catalogController = new AbortController());
    catalogLoading.value = true;
    error.value = "";
    selected.value = undefined;
    try {
      const values = await Promise.all([
        request<MCPServer[]>("/servers", { signal: controller.signal }),
        request<MCPTool[]>("/tools", { signal: controller.signal }),
        request<VirtualMCP[]>("/virtual-mcps", { signal: controller.signal }),
      ]);
      if (disposed || controller.signal.aborted) return;
      [servers.value, tools.value, virtuals.value] = values;
      const next = entries.value.some((value) => value.value === entry.value)
        ? entry.value
        : entries.value[0]?.value || "";
      // A changed entry is loaded by its watcher, avoiding a second detail request.
      if (next === entry.value) await loadEntry();
      else entry.value = next;
    } catch (cause) {
      if (!disposed && !controller.signal.aborted)
        error.value = (cause as Error).message;
    } finally {
      catalogLoading.value = false;
    }
  }
  onMounted(refresh);
  return {
    entry,
    entryItems,
    selectedEntry,
    selected,
    search,
    page,
    error,
    busy,
    loading,
    filtered,
    virtualMcpId,
    refresh,
  };
}
