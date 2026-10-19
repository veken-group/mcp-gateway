// Load only the JSON grammar and share one highlighter across expanded records.
let highlighter: Promise<import("shiki/core").HighlighterCore> | undefined;
export async function highlightJson(code: string) {
  highlighter ??= Promise.all([
    import("shiki/core"),
    import("shiki/engine/javascript"),
    import("shiki/langs/json.mjs"),
    import("shiki/themes/github-light.mjs"),
    import("shiki/themes/github-dark.mjs"),
  ])
    .then(
      ([
        { createHighlighterCore },
        { createJavaScriptRegexEngine },
        json,
        light,
        dark,
      ]) =>
        createHighlighterCore({
          langs: [json.default],
          themes: [light.default, dark.default],
          engine: createJavaScriptRegexEngine(),
        }),
    )
    .catch((error) => {
      highlighter = undefined;
      throw error;
    });
  return (await highlighter).codeToHtml(code, {
    lang: "json",
    themes: { light: "github-light", dark: "github-dark" },
  });
}
