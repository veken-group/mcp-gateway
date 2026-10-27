import { parseTestArguments, type TestField } from "./toolTestSchema.ts";

export type TestDrafts = Record<string, string | number>;

/** A non-representable value stays in JSON mode instead of being coerced by a control. */
export function createTestDrafts(
  value: Record<string, unknown>,
  fields: TestField[],
) {
  const drafts: Record<string, string> = Object.create(null);
  const present: Record<string, boolean> = Object.create(null);
  let needsJson = false;
  for (const field of fields) {
    const item = value[field.name];
    present[field.name] = Object.hasOwn(value, field.name);
    if (!present[field.name]) {
      drafts[field.name] = "";
      continue;
    }
    if (field.kind === "enum") {
      const index = (field.schema.enum as unknown[]).findIndex(
        (option) => JSON.stringify(option) === JSON.stringify(item),
      );
      drafts[field.name] = String(index);
      needsJson ||= index < 0;
    } else {
      drafts[field.name] =
        field.kind === "string" ? String(item ?? "") : JSON.stringify(item);
      needsJson ||=
        (field.kind === "string" && typeof item !== "string") ||
        (field.kind === "boolean" && typeof item !== "boolean") ||
        (["number", "integer"].includes(field.kind) &&
          typeof item !== "number");
    }
  }
  return { drafts, present, needsJson };
}

export function readTestDrafts(
  raw: string,
  fields: TestField[],
  drafts: TestDrafts,
  present: Record<string, boolean>,
  edited: Record<string, boolean>,
): Record<string, unknown> {
  const args = parseTestArguments(raw);
  for (const field of fields) {
    const text = String(drafts[field.name] ?? "");
    const empty = field.kind === "string" ? text === "" : text.trim() === "";
    if (
      !field.required &&
      empty &&
      (!present[field.name] || edited[field.name])
    ) {
      delete args[field.name];
      continue;
    }
    let value: unknown;
    try {
      if (field.kind === "string") value = text;
      else if (field.kind === "enum") {
        const options = field.schema.enum as unknown[];
        const index = Number(text);
        if (
          text === "" ||
          !Number.isInteger(index) ||
          !Object.hasOwn(options, index)
        )
          throw new Error("请选择枚举值");
        value = options[index];
      } else {
        value = JSON.parse(text);
        if (field.kind === "boolean" && typeof value !== "boolean")
          throw new Error("请输入布尔值");
        if (
          ["number", "integer"].includes(field.kind) &&
          (typeof value !== "number" ||
            !Number.isFinite(value) ||
            (field.kind === "integer" && !Number.isInteger(value)))
        )
          throw new Error("请输入有效数字");
      }
    } catch {
      throw new Error(
        `${field.name}：请输入有效的${field.kind === "json" ? " JSON" : "参数值"}`,
      );
    }
    // A tool may legitimately declare a property named __proto__.
    Object.defineProperty(args, field.name, {
      value,
      enumerable: true,
      writable: true,
      configurable: true,
    });
  }
  return args;
}
