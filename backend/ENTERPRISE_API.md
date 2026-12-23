# Enterprise MCP API

Use the employee base `/api/v1/mcp` and the admin base `/api/v1/admin/mcp/enterprise`. The server maps them to `/api/employee` and `/api/admin/enterprise` on separate gateway planes. Clients use their existing authenticated session. Only the server creates the short-lived gateway tokens.

Successful REST responses are HTTP 200 unless specified. The following example shows the envelope for an empty page.

```json
{"success":true,"code":"OK","message":"","data":{"items":[],"next_cursor":""}}
```

The tables below describe `data`. Paginated routes accept `limit` (1–200, default 50) and an opaque `cursor`. Pass the previous `next_cursor` unchanged and stop at `""`. Keep the same filters across pages. Use HTTP status plus `code` or `reason_code` for errors. The proxy can omit other fields. Treat all responses as private and do not store them in shared caches.

## Employee

| Method and suffix | Delegated scope | Request | Response |
|---|---|---|---|
| GET /endpoints | `endpoints:read` | Pagination | `{items: Endpoint[], next_cursor: string, cacheScope: "private"}` |
| POST /approvals | `approvals:create` | `{slug: string, gateway_name: string, arguments: object, reason?: string}` | HTTP 201 with `{approval: Approval}` |
| GET /approvals/mine | `approvals:read:self` | Pagination and optional `status` | `{items: Approval[], next_cursor: string}` |

The employee token has the single audience `veken-mcp-gateway-employee`, exactly one scope, a maximum lifetime of 120 seconds and no slug claim. Endpoint visibility is evaluated before pagination. Only visible tools appear. Use the returned `path` to invoke them.

## Admin

| Method and suffix | Request | Response |
|---|---|---|
| GET /approvals | Pagination and optional `status` | `{items: Approval[], next_cursor: string}` |
| GET /approvals/{id} | UUID path parameter | `{approval: Approval, arguments: object}` with sensitive values redacted |
| POST /approvals/{id}/decision | `{decision: "approve" \| "reject", note?: string, expected_version: number}` | `{approval: Approval}` |
| GET /audits | Pagination and optional `decision`, `slug`, `user_id` | `{items: Audit[], next_cursor: string}` |
| GET /audits/summary | Optional RFC3339 `from` inclusive and `to` exclusive | `{total: number, by_decision: Record<Decision, number>}` |
| POST /simulate | `{roles: string[], department_ids: string[], slug?: string}` | `{items: ToolVerdict[]}` including denied and indeterminate tools |
| GET /policies | None | `{default_deny: true, policy_version: number, items: Policy[]}` |
| PUT /policies | `PolicyUpdate` below | `{policy: Policy, policy_version: number}` |

Use the approval's latest `version` for `expected_version`. Self-review returns 403. A stale version, expired request or completed decision returns 409. Refresh the row on conflict. Pending requests expire after 30 minutes. Approval starts a new 10-minute window for a single dispatch. Keep reasons and notes under 2,049 UTF-8 bytes. Credential-bearing arguments are rejected. Only the admin detail route includes the review snapshot.

## JSON field types

```ts
type Timestamp = string // RFC3339
type Decision = "allow" | "deny" | "approval_required" | "indeterminate"
type Risk = "read_public" | "read_sensitive" | "write_low" | "write_high" | "critical"
type Status = "pending" | "approved" | "rejected" | "consumed" | "expired"
type Endpoint = { slug: string, name: string, path: string, tools: ToolVerdict[] }
type ToolVerdict = {
  tool_id: string, slug: string, gateway_name: string, visible: boolean,
  decision: Decision, reason_code: string, risk_level: Risk,
  policy_version: number, tool_revision: string
}
type Approval = {
  id: string, user_id: string, employee_no: string, display_name: string,
  slug: string, gateway_name: string, risk_level: Risk, authz_version: number,
  policy_version: number, tool_revision: string, version: number, status: Status,
  reviewer_id: string | null, reason: string, reviewer_note: string,
  expires_at: Timestamp, created_at: Timestamp, reviewed_at: Timestamp | null,
  consumed_at: Timestamp | null
}
type Audit = {
  id: number, user_id: string, slug: string, gateway_name: string, action: string,
  decision: Decision, reason_code: string, risk_level: Risk | "",
  authz_version: number, policy_version: number, tool_revision: string,
  created_at: Timestamp
}
type Policy = {
  tool_id: string, slug: string, namespace: string, gateway_name: string,
  risk_level: Risk, approved: boolean, allowed_roles: string[],
  allowed_departments: string[], requires_approval: boolean,
  credential_mode: "shared_service" | "trusted_user_assertion" | "user_delegated_oauth",
  credential_audience?: string, credential_header?: string, credential_env_ref?: string,
  approved_tool_revision: string, policy_version: number, updated_by: string,
  updated_at: Timestamp
}
type PolicyUpdate = ({tool_id: string} | {slug: string, gateway_name: string}) &
  Partial<Omit<Policy, "approved_tool_revision" | "policy_version" | "updated_by" | "updated_at">>
```

Tool IDs follow `slug:gateway_name`. Set `allowed_departments` to `["*"]` to permit all departments. An empty array denies access. Explicit `approved: true` binds the current observed SHA-256 revision on the server. A changed or removed tool requires a fresh approval even after the definition reverts. Existing policies without a bound revision also require reapproval. Simulation reads the current catalog and policies without consuming tickets or fetching credentials.

## MCP transport

Use `/proxy/mcp/{slug}` with JSON-RPC 2.0. For a reviewed call, send the approval UUID in `X-Veken-Approval-Id` with the same user, device, login session, target and arguments. Missing approval returns HTTP 403 with `reason_code: "APPROVAL_REQUIRED"`. A mismatched or replayed ticket fails with `INVALID_APPROVAL` at preflight. Always inspect JSON-RPC errors as well, including after a concurrent dispatch.

- Modern clients send `MCP-Protocol-Version: 2026-07-28` and `Mcp-Method` matching `server/discover`, `tools/list` or `tools/call`. Only a call carries `Mcp-Name`, matching `params.name`. Include both metadata keys below. A version negotiation error can contain `error.data.supported` and `error.data.requested`.
- Legacy clients send `initialize` with `params.protocolVersion: "2025-11-25"`. The initial protocol header is optional. Echo the returned `Mcp-Session-Id` on `notifications/initialized`, the event-stream GET, `tools/list` and `tools/call`. Method and name headers are optional. Start a new session after an authorization version change.

```json
{
  "jsonrpc": "2.0",
  "id": 1,
  "method": "tools/list",
  "params": {
    "_meta": {
      "io.modelcontextprotocol/protocolVersion": "2026-07-28",
      "io.modelcontextprotocol/clientCapabilities": {}
    }
  }
}
```

The sample handbook is disabled by default. Enable it with `VEKEN_MCP_BUILTIN_POLICY_ENABLED=true`. Override the default `veken-policy` slug with `VEKEN_MCP_BUILTIN_POLICY_SLUG`. Both slugs remain reserved.
