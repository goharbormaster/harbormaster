import "@testing-library/jest-dom/vitest";
import { cleanup } from "@testing-library/react";
import { afterEach } from "vitest";

// Testing Library auto-cleanup relies on globals; vitest runs without them.
afterEach(() => cleanup());
