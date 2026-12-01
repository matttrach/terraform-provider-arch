// The generated specs call describe/it as globals (Jest style).
// Expose node:test's versions so the target needs no npm dependencies.
import { describe, it } from "node:test";

Object.assign(globalThis, { describe, it });
