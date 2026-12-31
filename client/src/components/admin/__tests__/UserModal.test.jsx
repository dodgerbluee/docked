import React from "react";
import { it, expect, vi, beforeEach } from "vitest";
import { act, fireEvent, render, screen } from "@testing-library/react";
import UserModal from "../UserModal";
import { graphqlClient } from "../../../graphql/client";

vi.mock("../../../graphql/client", () => ({
  graphqlClient: { query: vi.fn(), mutation: vi.fn() },
}));

const own = "Your current password";
const field = () => screen.queryByLabelText(new RegExp(`^${own}`));
const type = (label, value) =>
  fireEvent.change(screen.getByLabelText(label), { target: { value } });
const click = (role, name) => act(async () => fireEvent.click(screen.getByRole(role, { name })));
const answer = (result) =>
  graphqlClient.mutation.mockReturnValue({ toPromise: async () => result });
const sent = () => graphqlClient.mutation.mock.calls.at(-1)[1].input;
const show = async (user) => {
  const onClose = vi.fn();
  await act(async () =>
    render(<UserModal user={user} isYou={false} onSaved={vi.fn()} onClose={onClose} />)
  );
  return onClose;
};

const sam = { id: "2", username: "sam", role: "MEMBER", createdAt: "2026-01-01T00:00:00Z" };

beforeEach(() => {
  graphqlClient.mutation.mockReset();
  graphqlClient.query.mockReturnValue({ toPromise: async () => ({ data: {} }) });
  answer({ data: { updateUser: { id: "2" }, createUser: { id: "3" } } });
});

it("adds an ordinary user without asking for a password", async () => {
  await show(null);
  type(/^Username/, "rosemary");
  type(/^Password/, "a long password");
  expect(field()).toBeNull();
  await click("button", "Add user");
  expect(sent()).not.toHaveProperty("currentPassword");
});

it("asks when the new user is an instance admin", async () => {
  await show(null);
  type(/^Username/, "rosemary");
  type(/^Password/, "a long password");
  await click("checkbox", /^Instance admin/);
  expect(field()).toBeRequired();
  fireEvent.change(field(), { target: { value: "mine" } });
  await click("button", "Add user");
  expect(sent()).toMatchObject({ instanceAdmin: true, currentPassword: "mine" });
});

it("asks for a new password and stays open when it is refused", async () => {
  const onClose = await show(sam);
  expect(field()).toBeNull();
  type(/^New password/, "a long password");
  fireEvent.change(field(), { target: { value: "wrong" } });
  const message = "current password is incorrect";
  answer({ error: { message: `[GraphQL] ${message}`, graphQLErrors: [{ message }] } });
  await click("button", "Save");
  expect(screen.getByText("current password is incorrect")).toBeInTheDocument();
  expect(onClose).not.toHaveBeenCalled();
});

it("does not ask to demote or disable an instance admin", async () => {
  await show({ ...sam, role: "ADMINISTRATOR", instanceAdmin: true });
  expect(field()).toBeNull();
  await click("checkbox", /^Instance admin/);
  await click("checkbox", /^Disabled/);
  expect(field()).toBeNull();
  await click("button", "Save");
  expect(sent()).not.toHaveProperty("currentPassword");
});
