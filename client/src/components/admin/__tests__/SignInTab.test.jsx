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
  expect(screen.queryByLabelText("What is this provider?")).toBeNull();
  await click("button", "Add provider");
  expect(onSave.mock.calls[0][0]).not.toHaveProperty("sameProvider");
  expect(await screen.findByLabelText("What is this provider?")).toBeRequired();
  type("What is this provider?", "different");
  await click("button", "Add provider");
  expect(onSave).toHaveBeenLastCalledWith(expect.objectContaining({ sameProvider: false }));
});
