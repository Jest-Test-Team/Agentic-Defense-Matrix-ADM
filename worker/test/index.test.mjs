import assert from "node:assert/strict";
import { test } from "node:test";
import worker from "../src/index.ts";

test("an upstream failure is logged, not returned to the client", async (t) => {
  t.mock.method(globalThis, "fetch", async () => {
    throw new Error("connect ECONNREFUSED 10.0.0.7:8090 at internal/socket.js:42");
  });
  const log = t.mock.method(console, "error", () => {});

  const res = await worker.fetch(new Request("https://proxy.example/api/stats"), {
    ADM_ANALYSIS_URL: "http://10.0.0.7:8090",
  });

  assert.equal(res.status, 502);
  assert.equal(res.headers.get("Access-Control-Allow-Origin"), "*");
  assert.deepEqual(await res.json(), { error: "upstream unreachable" });
  assert.equal(log.mock.callCount(), 1);
  assert.match(String(log.mock.calls[0].arguments), /ECONNREFUSED/);
});
