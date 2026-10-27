// Share the JSON / shell highlighter across records and connection examples.
let highlighter: Promise<import("shiki/core").HighlighterCore> | undefined;
export async function highlightCode(
  code: string,
  language: "json" | "shell" | "text" = "json",
) {
  highlighter ??= Promise.all([
    import("shiki/core"),
    import("shiki/engine/javascript"),
    import("shiki/langs/json.mjs"),
    import("shiki/themes/github-light.mjs"),
    import("shiki/langs/shellscript.mjs"),
    import("shiki/themes/github-dark.mjs"),
  ])
    .then(
      ([
        { createHighlighterCore },
        { createJavaScriptRegexEngine },
        json,
        light,
        shell,
        dark,
      ]) =>
        createHighlighterCore({
          langs: [json.default, shell.default],
          themes: [light.default, dark.default],
          engine: createJavaScriptRegexEngine(),
        }),
    )
    .catch((error) => {
      highlighter = undefined;
      throw error;
    });
  return (await highlighter).codeToHtml(code, {
    lang: language === "shell" ? "shellscript" : language,
    themes: { light: "github-light", dark: "github-dark" },
  });
}
