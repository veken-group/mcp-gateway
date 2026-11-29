import type {
  AnalysisOptions,
  AnalysisQuery,
  AnalysisResult,
} from "~/types/analysis";
import { beijingInput } from "~/utils/analysis/format";
import { useGatewayClient } from "~/composables/useGatewayClient";
export function useAnalysis() {
  const client = useGatewayClient();
  const preset = ref("24h");
  const serverIds = ref<number[]>([]);
  const toolName = ref("*");
  const bucketSeconds = ref(0);
  const compare = ref(true);
  const customFrom = ref(beijingInput(new Date(Date.now() - 86400000)));
  const customTo = ref(beijingInput(new Date()));
  const options = ref<AnalysisOptions>({ servers: [], tools: [] });
  const data = shallowRef<AnalysisResult>();
  const loading = ref(false);
  const error = ref("");
  const optionError = ref("");
  let sequence = 0;
  const servers = computed(() =>
    options.value.servers.map((s) => ({
      ...s,
      label: s.name + (s.deleted ? "（已删除）" : ""),
    })),
  );
  const tools = computed(() =>
    [
      { label: "全部工具", value: "*" },
      ...options.value.tools
        .filter(
          (t) =>
            !serverIds.value.length || serverIds.value.includes(t.serverId),
        )
        .map((t) => ({ label: t.name, value: t.name })),
    ].filter((t, i, a) => a.findIndex((v) => v.value === t.value) === i),
  );
  watch(tools, () => {
    if (!tools.value.some((t) => t.value === toolName.value))
      toolName.value = "*";
  });
  async function loadOptions() {
    try {
      options.value = await client.request<AnalysisOptions>("/analysis/options");
      optionError.value = "";
    } catch (e) {
      optionError.value = (e as Error).message || "筛选选项读取失败";
    }
  }
  async function refresh() {
    void loadOptions();
    const request = ++sequence;
    loading.value = true;
    error.value = "";
    try {
      const now = new Date();
      const duration = (
        {
          "1h": 3600000,
          "6h": 21600000,
          "24h": 86400000,
          "7d": 604800000,
          "30d": 2592000000,
        } as Record<string, number>
      )[preset.value];
      const from =
        preset.value === "custom"
          ? new Date(`${customFrom.value}:00+08:00`)
          : new Date(now.getTime() - (duration || 86400000));
      const to =
        preset.value === "custom"
          ? new Date(`${customTo.value}:00+08:00`)
          : now;
      if (
        !Number.isFinite(from.getTime()) ||
        !Number.isFinite(to.getTime()) ||
        from >= to
      )
        throw new Error("请选择有效的开始和结束时间");
      const query: AnalysisQuery = {
        from: from.toISOString(),
        to: to.toISOString(),
        serverIds: [...serverIds.value],
        toolName: toolName.value === "*" ? "" : toolName.value,
        bucketSeconds: bucketSeconds.value,
        compare: compare.value,
      };
      const result = await client.request<AnalysisResult>(
        "/analysis",
        "POST",
        query,
      );
      if (request === sequence) data.value = result;
    } catch (e) {
      if (request === sequence)
        error.value = (e as Error).message || "分析请求失败";
    } finally {
      if (request === sequence) loading.value = false;
    }
  }
  function focusServer(id: number) {
    serverIds.value = [id];
    toolName.value = "*";
    return refresh();
  }
  function focusTool(name: string, id: number) {
    serverIds.value = id ? [id] : [];
    toolName.value = name;
    return refresh();
  }
  function reset() {
    preset.value = "24h";
    serverIds.value = [];
    toolName.value = "*";
    bucketSeconds.value = 0;
    compare.value = true;
    return refresh();
  }
  onMounted(() => {
    void refresh();
  });
  onBeforeUnmount(() => {
    sequence++;
  });
  return {
    preset,
    serverIds,
    toolName,
    bucketSeconds,
    compare,
    customFrom,
    customTo,
    options,
    servers,
    tools,
    data,
    loading,
    error,
    optionError,
    loadOptions,
    refresh,
    focusServer,
    focusTool,
    reset,
  };
}
