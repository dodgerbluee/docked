import { it, expect, vi } from "vitest";

it("passes on the server's words without a [GraphQL] prefix", async () => {
  vi.stubGlobal("localStorage", { getItem: () => null, setItem: () => {}, removeItem: () => {} });
  vi.stubGlobal(
    "fetch",
    vi.fn(
      async () =>
        new Response(JSON.stringify({ data: null, errors: [{ message: "Webhook not found" }] }), {
          status: 200,
          headers: { "Content-Type": "application/json" },
        })
    )
  );
  const { graphqlClient } = await import("../client");
  const { error } = await graphqlClient.query("query Ping { ping }").toPromise();
  expect(error.message).toBe("Webhook not found");
  expect(error.graphQLErrors).toHaveLength(1);
});
