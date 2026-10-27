export type Schema = Record<string, unknown>;
export interface TestField {
  name: string;
  label: string;
  description: string;
  required: boolean;
  kind: "string" | "number" | "integer" | "boolean" | "enum" | "json";
  schema: Schema;
}
export function testFields(schema: Schema): TestField[] | null {
  if (
    schema.type !== "object" ||
    ["$ref", "oneOf", "anyOf", "allOf", "if", "not"].some(
      (key) => key in schema,
    )
  )
    return null;
  const properties = schema.properties as Record<string, unknown> | undefined;
  const required = Array.isArray(schema.required) ? schema.required : [];
  return Object.entries(properties || {}).map(([name, raw]) => {
    const property = raw && typeof raw === "object" ? (raw as Schema) : {};
    const basic = ["string", "number", "integer", "boolean"].includes(
      String(property.type),
    );
    return {
      name,
      label: typeof property.title === "string" ? property.title : name,
      description:
        typeof property.description === "string" ? property.description : "",
      required: required.includes(name),
      kind: Array.isArray(property.enum)
        ? "enum"
        : basic &&
            !["$ref", "oneOf", "anyOf", "allOf"].some((key) => key in property)
          ? (property.type as TestField["kind"])
          : "json",
      schema: property,
    };
  });
}
export function testDefaults(schema: Schema): Record<string, unknown> {
  const result: Record<string, unknown> = Object.create(null);
  const properties = schema.properties as Record<string, Schema> | undefined;
  for (const [name, field] of Object.entries(properties || {}))
    if (field && typeof field === "object" && Object.hasOwn(field, "default"))
      result[name] = field.default;
  return result;
}
export function parseTestArguments(text: string): Record<string, unknown> {
  const value: unknown = JSON.parse(jsonWithoutComments(text));
  if (!value || typeof value !== "object" || Array.isArray(value))
    throw new Error("参数必须是 JSON 对象");
  return value as Record<string, unknown>;
}

/** Strip JSONC comments without changing comment-like text inside string values. */
function jsonWithoutComments(text: string): string {
  let result = "",
    quoted = false,
    escaped = false;
  for (let i = 0; i < text.length; i++) {
    const c = text[i]!;
    if (quoted) {
      result += c;
      if (escaped) escaped = false;
      else if (c === "\\") escaped = true;
      else if (c === '"') quoted = false;
    } else if (c === '"') {
      quoted = true;
      result += c;
    } else if (c === "/" && text[i + 1] === "/") {
      while (i < text.length && text[i] !== "\n") i++;
      result += "\n";
    } else if (c === "/" && text[i + 1] === "*") {
      i += 2;
      while (i < text.length && !(text[i] === "*" && text[i + 1] === "/")) {
        result += text[i] === "\n" ? "\n" : " ";
        i++;
      }
      if (i >= text.length) throw new Error("JSON 注释未结束");
      i++;
      result += " ";
    } else result += c;
  }
  // JSONC permits a trailing comma, including after uncommenting an optional field.
  let clean = "";
  quoted = false;
  escaped = false;
  let previous = "";
  for (let i = 0; i < result.length; i++) {
    const c = result[i]!;
    if (!quoted && c === ",") {
      let next = i + 1;
      while (next < result.length && /\s/.test(result[next]!)) next++;
      if (
        (result[next] === "}" || result[next] === "]") &&
        previous &&
        !"[{,:".includes(previous)
      )
        continue;
    }
    clean += c;
    if (!/\s/.test(c)) previous = c;
    if (quoted && escaped) escaped = false;
    else if (quoted && c === "\\") escaped = true;
    else if (c === '"') quoted = !quoted;
  }
  return clean;
}

function fieldExample(schema: Schema): unknown {
  if (Object.hasOwn(schema, "default")) return schema.default;
  if (Array.isArray(schema.enum)) return schema.enum[0] ?? null;
  switch (schema.type) {
    case "string":
      return "";
    case "number":
    case "integer":
      return 0;
    case "boolean":
      return false;
    case "array":
      return [];
    case "object":
      return {};
    default:
      return null;
  }
}

/** Missing optional fields are visible as commented examples, never implicit arguments. */
export function formatTestArguments(
  value: Record<string, unknown>,
  schema: Schema,
): string {
  const properties = (schema.properties || {}) as Record<string, Schema>;
  const required = Array.isArray(schema.required) ? schema.required : [];
  const lines: string[] = [];
  // Use the same properties order as testFields, including optional examples.
  const names = [
    ...Object.keys(properties),
    ...Object.keys(value).filter((name) => !Object.hasOwn(properties, name)),
  ];
  for (const name of names) {
    if (!Object.hasOwn(value, name)) {
      if (required.includes(name)) continue;
      const property = properties[name];
      const example =
        property && typeof property === "object"
          ? fieldExample(property)
          : null;
      lines.push(
        `  // ${JSON.stringify(name)}: ${JSON.stringify(example)}, // 可选，取消注释后提交`,
      );
      continue;
    }
    if (Object.hasOwn(properties, name) && !required.includes(name))
      lines.push("  // 可选");
    lines.push(
      ...`  ${JSON.stringify(name)}: ${JSON.stringify(value[name], null, 2)},`
        .split("\n")
        .map((line, i) => (i ? `  ${line}` : line)),
    );
  }
  return lines.length ? `{\n${lines.join("\n")}\n}` : "{}";
}
