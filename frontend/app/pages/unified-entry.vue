<template>
  <GatewayPage title="统一入口配置" flush>
    <SearchEntry scope="global" flush>
      <template #connection>
        <SettingsSection title="接入地址" description="统一 /mcp 入口汇总所有已启用 MCP Server 的工具，以下配置均作用于此入口。">
          <McpConnectCard path="/mcp" bare />
        </SettingsSection>
      </template>
    </SearchEntry>
  </GatewayPage>
</template>
