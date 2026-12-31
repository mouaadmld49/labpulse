import js from "@eslint/js";
import hooks from "eslint-plugin-react-hooks";
import { defineConfig, globalIgnores } from "eslint/config";
import tseslint from "typescript-eslint";

export default defineConfig(
  globalIgnores(["dist", "src/lib/api.gen.ts", "playwright-report", "test-results"]),
  js.configs.recommended,
  tseslint.configs.strict,
  hooks.configs.flat.recommended,
  {
    files: ["src/**/*.tsx"],
    rules: {
      // Physical sides break the Arabic layout: use ms-, me-, ps-, pe-, start-, end-.
      "no-restricted-syntax": [
        "error",
        {
          selector:
            "Literal[value=/(^|\\s|:)-?(ml|mr|pl|pr|left|right|border-l|border-r|rounded-l|rounded-r|text-left|text-right)(-|\\s|$)/]",
          message: "Use logical CSS properties (ms-, me-, ps-, pe-, start-, end-).",
        },
      ],
    },
  },
);
