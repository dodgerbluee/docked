import React from "react";
import { it, expect, vi, beforeEach } from "vitest";
import { act, fireEvent, render, screen } from "@testing-library/react";
import SignInTab from "../SignInTab";
import SSOProviderModal from "../SSOProviderModal";
import { useSSOProviders } from "../../../hooks/useSSOProviders";

vi.mock("../../../hooks/useSSOProviders", () => ({ useSSOProviders: vi.fn() }));
const updateSettings = vi.fn(async () => ({ success: true }));
beforeEach(() => updateSettings.mockClear());

const tab = (allowLocalLogin) => {
  useSSOProviders.mockReturnValue({ settings: { allowLocalLogin }, providers: [], updateSettings });
  return render(<SignInTab />);
};
const click = (role, name) => act(async () => fireEvent.click(screen.getByRole(role, { name })));

it("asks before turning password sign-in off, not before turning it on", async () => {
  const { unmount } = tab(true);
  await click("switch", "Sign in with a password");
  expect(updateSettings).not.toHaveBeenCalled();
  expect(screen.getByRole("dialog", { name: "Turn off password sign-in?" })).toBeInTheDocument();
  await click("button", "Turn off");
  expect(updateSettings).toHaveBeenCalledWith({ allowLocalLogin: false });
  unmount();
  tab(false);
  await click("switch", "Sign in with a password");
  expect(updateSettings).toHaveBeenLastCalledWith({ allowLocalLogin: true });
});

it("asks what a new issuer address means", async () => {
  const onSave = vi.fn(async () => {});
  const provider = {
    id: 1,
    name: "sso",
    displayName: "SSO",
    issuerUrl: "https://one.example.com/",
    clientId: "c",
  };
  render(
    <SSOProviderModal provider={provider} onSave={onSave} onTest={vi.fn()} onClose={vi.fn()} />
  );
  const type = (label, value) =>
    fireEvent.change(screen.getByLabelText(label), { target: { value } });
  const question = "What is at the new address?";
  type(/^Issuer address/, "https://one.example.com");
  expect(screen.queryByLabelText(question)).toBeNull();
  type(/^Issuer address/, "https://two.example.com");
  expect(screen.getByLabelText(question)).toBeRequired();
  type(question, "same");
  type(/^Client secret/, "s");
  type(/^Your current password/, "mine");
  await click("button", "Save");
  expect(onSave).toHaveBeenCalledWith(expect.objectContaining({ sameProvider: true }));
});

it("asks when a new provider has the short name of an earlier one", async () => {
  const asked = Object.assign(new Error("Accounts are connected"), { code: "SAME_PROVIDER" });
  const onSave = vi.fn().mockRejectedValueOnce(asked).mockResolvedValue();
  render(<SSOProviderModal onSave={onSave} onTest={vi.fn()} onClose={vi.fn()} />);
  const type = (label, value) =>
    fireEvent.change(screen.getByLabelText(label), { target: { value } });
  type(/^Name/, "Home");
  type(/^Short name/, "home");
  type(/^Issuer address/, "https://one.example.com");
  type(/^Client ID/, "docked");
  type(/^Client secret/, "s");
  type(/^Your current password/, "mine");
  expect(screen.queryByLabelText("What is this provider?")).toBeNull();
  await click("button", "Add provider");
  expect(onSave.mock.calls[0][0]).not.toHaveProperty("sameProvider");
  expect(await screen.findByLabelText("What is this provider?")).toBeRequired();
  type("What is this provider?", "different");
  await click("button", "Add provider");
  expect(onSave).toHaveBeenLastCalledWith(expect.objectContaining({ sameProvider: false }));
});

it("asks for the own password when a provider changes who vouches for people", async () => {
  const provider = {
    id: 1,
    name: "sso",
    displayName: "SSO",
    providerType: "generic_oidc",
    issuerUrl: "https://one.example.com",
    clientId: "c",
    defaultRole: "Member",
    autoRegister: true,
    enabled: true,
  };
  const onSave = vi.fn(async () => {});
  const field = () => screen.queryByLabelText(/^Your current password/);
  const type = (label, value) =>
    fireEvent.change(screen.getByLabelText(label), { target: { value } });
  const open = (changes) =>
    render(
      <SSOProviderModal
        provider={{ ...provider, ...changes }}
        onSave={onSave}
        onTest={vi.fn()}
        onClose={vi.fn()}
      />
    );

  const first = open();
  type(/^Name/, "Renamed");
  await click("checkbox", "Show on the sign-in page");
  expect(field()).toBeNull();
  for (const [label, value, back] of [
    [/^Type/, "authentik", "generic_oidc"],
    [/^Issuer address/, "https://two.example.com", provider.issuerUrl],
    [/^Client ID/, "other", "c"],
    [/^Client secret/, "s", ""],
    [/^Role of new accounts/, "Administrator", "Member"],
  ]) {
    type(label, value);
    expect(field()).toBeRequired();
    type(label, back);
    expect(field()).toBeNull();
  }
  await click("button", "Save");
  expect(onSave.mock.calls[0][0]).not.toHaveProperty("currentPassword");
  first.unmount();

  open({ enabled: false });
  await click("checkbox", "Show on the sign-in page");
  fireEvent.change(field(), { target: { value: "mine" } });
  await click("button", "Save");
  expect(onSave).toHaveBeenLastCalledWith(
    expect.objectContaining({ enabled: true, currentPassword: "mine" })
  );
});
