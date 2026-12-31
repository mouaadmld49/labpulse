import { expect, test } from "vitest";
import { ApiError, unwrap } from "./api";

const reply = (status: number, error?: unknown) =>
  Promise.resolve({ error, response: new Response(null, { status }) });

test("unwrap turns every failure into a code the interface can translate", async () => {
  await expect(unwrap(reply(409, { code: "email_taken" }))).rejects.toMatchObject({
    code: "email_taken",
  });
  await expect(unwrap(reply(502, "Bad gateway"))).rejects.toMatchObject({ code: "network" });
  await expect(unwrap(reply(500, "oops"))).rejects.toMatchObject({ code: "unknown" });
  await expect(unwrap(Promise.reject(new TypeError("fetch")))).rejects.toBeInstanceOf(ApiError);
});
