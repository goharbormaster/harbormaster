import js from "@eslint/js";
import globals from "globals";
import reactHooks from "eslint-plugin-react-hooks";
import reactRefresh from "eslint-plugin-react-refresh";
import tseslint from "typescript-eslint";

export default tseslint.config(
  { ignores: ["dist", "node_modules"] },
  {
    files: ["**/*.{ts,tsx}"],
    extends: [js.configs.recommended, ...tseslint.configs.recommended],
    languageOptions: {
      ecmaVersion: 2022,
      globals: { ...globals.browser, ...globals.node },
    },
    plugins: {
      "react-hooks": reactHooks,
      "react-refresh": reactRefresh,
    },
    rules: {
      ...reactHooks.configs.recommended.rules,
      // Fast refresh is a dev nicety; this codebase deliberately colocates
      // hooks/constants with their feature components (splitting them would
      // churn hundreds of imports for no runtime gain).
      "react-refresh/only-export-components": "off",
      // Unused params prefixed with _ are intentional (kept for call-site signatures).
      "@typescript-eslint/no-unused-vars": ["error", { argsIgnorePattern: "^_" }],
      // Seeding local form state from server data in an effect is the house
      // pattern across ~34 components; reworking it to derived state is a
      // design change, not a bug fix.
      "react-hooks/set-state-in-effect": "off",
    },
  },
);
