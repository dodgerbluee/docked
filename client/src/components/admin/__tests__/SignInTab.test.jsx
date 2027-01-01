import React from "react";
import { it, expect, vi, beforeEach } from "vitest";
import { act, fireEvent, render, screen, within } from "@testing-library/react";
import SignInTab from "../SignInTab";
import SSOProviderModal from "../SSOProviderModal";
import { useSSOProviders } from "../../../hooks/useSSOProviders";

vi.mock("../../../hooks/useSSOProviders", () => ({ useSSOProviders: vi.fn() }));
const CALLBACK = "https://docked.example.com/api/auth/oauth/callback";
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
    <SSOProviderModal
      provider={provider}
      callback={CALLBACK}
      onSave={onSave}
      onTest={vi.fn()}
      onClose={vi.fn()}
    />
  );
  const type = (label, value) =>
    fireEvent.change(screen.getByLabelText(label), { target: { value } });
  const question = "What is at the new address?";
  type(/^Address/, "https://one.example.com");
  expect(screen.queryByLabelText(question)).toBeNull();
  type(/^Address/, "https://two.example.com");
  expect(screen.getByLabelText(question)).toBeRequired();
  type(question, "same");
  type(/^Client secret/, "s");
  type(/^Your current password/, "mine");
  await click("button", "Save provider");
  expect(onSave).toHaveBeenCalledWith(expect.objectContaining({ sameProvider: true }));
});

it("asks when earlier accounts are connected under the name of a new provider", async () => {
  const asked = Object.assign(new Error("Accounts are connected"), {
    code: "SAME_PROVIDER",
    providerName: "home",
  });
  const onSave = vi.fn().mockRejectedValueOnce(asked).mockResolvedValue();
  render(
    <SSOProviderModal callback={CALLBACK} onSave={onSave} onTest={vi.fn()} onClose={vi.fn()} />
  );
  const type = (label, value) =>
    fireEvent.change(screen.getByLabelText(label), { target: { value } });
  type(/^Name on the button/, "Home");
  type(/^Address/, "https://one.example.com");
  type(/^Client ID/, "docked");
  type(/^Client secret/, "s");
  type(/^Your current password/, "mine");
  expect(screen.queryByLabelText("What is this provider?")).toBeNull();
  await click("button", "Add provider");
  for (const left of ["sameProvider", "name", "providerType"])
    expect(onSave.mock.calls[0][0]).not.toHaveProperty(left);
  expect(onSave.mock.calls[0][0]).toMatchObject({ autoRegister: false, enabled: true });
  expect(await screen.findByLabelText("What is this provider?")).toBeRequired();
  type("What is this provider?", "different");
  // The answer stays with the name it was asked about.
  type(/^Name on the button/, "Other");
  await click("button", "Add provider");
  expect(onSave).toHaveBeenLastCalledWith(
    expect.objectContaining({ sameProvider: false, name: "home" })
  );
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
        callback={CALLBACK}
        onSave={onSave}
        onTest={vi.fn()}
        onClose={vi.fn()}
      />
    );

  const first = open();
  type(/^Name on the button/, "Renamed");
  await click("switch", "On");
  expect(field()).toBeNull();
  for (const [label, value, back] of [
    [/^Address/, "https://two.example.com", provider.issuerUrl],
    [/^Client ID/, "other", "c"],
    [/^Client secret/, "s", ""],
    [/^Role of new accounts/, "Administrator", "Member"],
  ]) {
    type(label, value);
    expect(field()).toBeRequired();
    type(label, back);
    expect(field()).toBeNull();
  }
  await click("button", "Save provider");
  expect(onSave.mock.calls[0][0]).not.toHaveProperty("currentPassword");
  first.unmount();

  open({ enabled: false });
  await click("switch", "On");
  fireEvent.change(field(), { target: { value: "mine" } });
  await click("button", "Save provider");
  expect(onSave).toHaveBeenLastCalledWith(
    expect.objectContaining({ enabled: true, currentPassword: "mine" })
  );
});

it("shows the page's callback address in the popup and copies it", async () => {
  const writeText = vi.fn(async () => {});
  vi.stubGlobal("navigator", { ...navigator, clipboard: { writeText } });
  vi.useFakeTimers();
  try {
    tab(true);
    await click("button", "Add provider");
    const dialog = within(screen.getByRole("dialog", { name: "Add provider" }));
    const address = `${window.location.origin}/api/auth/oauth/callback`;
    expect(dialog.getByText(address)).toBeInTheDocument();
    const copy = dialog.getByRole("button", { name: "Copy callback address" });
    await act(async () => fireEvent.click(copy));
    expect(writeText).toHaveBeenCalledWith(address);
    expect(copy).toHaveTextContent("Copied");
    act(() => vi.advanceTimersByTime(2000));
    expect(copy).toHaveTextContent(/^Copy$/);

    writeText.mockRejectedValueOnce(new Error("not allowed"));
    await act(async () => fireEvent.click(copy));
    expect(dialog.getByText(/Select the address and copy it yourself/)).toBeInTheDocument();
  } finally {
    vi.useRealTimers();
    vi.unstubAllGlobals();
  }
});

it("tests the unsaved settings and drops the result when they change", async () => {
  const onTest = vi.fn(async () => ({ works: false, reason: "No answer" }));
  render(
    <SSOProviderModal callback={CALLBACK} onSave={vi.fn()} onTest={onTest} onClose={vi.fn()} />
  );
  const type = (label, value) =>
    fireEvent.change(screen.getByLabelText(label), { target: { value } });
  const issuerUrl = "https://one.example.com";
  expect(screen.getByText("Tries these settings without saving")).toBeInTheDocument();
  expect(screen.getByRole("button", { name: "Test" })).toBeDisabled();
  type(/^Address/, issuerUrl);
  await click("button", "Test");
  expect(onTest).toHaveBeenCalledWith({ issuerUrl, clientId: "" });
  expect(screen.getByText("No answer")).toBeInTheDocument();
  type(/^Client ID/, "docked");
  expect(screen.queryByText("No answer")).toBeNull();
  type(/^Client secret/, "s");
  onTest.mockResolvedValueOnce({ works: true, reason: null });
  await click("button", "Test");
  expect(onTest).toHaveBeenLastCalledWith({ issuerUrl, clientId: "docked", clientSecret: "s" });
  expect(screen.getByText("It works").className).toMatch(/good/);
  type(/^Client secret/, "other");
  expect(screen.queryByText("It works")).toBeNull();
});

it("names the saved provider in a test and sends no secret that was not typed", async () => {
  const onTest = vi.fn(async () => ({ works: null, reason: "Enter the client ID and secret" }));
  const provider = { id: "7", name: "sso", displayName: "SSO", clientId: "c" };
  provider.issuerUrl = "https://one.example.com";
  const props = { callback: CALLBACK, onSave: vi.fn(), onTest, onClose: vi.fn() };
  render(<SSOProviderModal provider={provider} {...props} />);
  await click("button", "Test");
  expect(onTest).toHaveBeenCalledWith({ id: "7", issuerUrl: provider.issuerUrl, clientId: "c" });
  expect(screen.getByText("Enter the client ID and secret")).toBeInTheDocument();
});

it("tests the saved settings from the row", async () => {
  const testConnection = vi.fn(async () => ({ works: true, reason: null }));
  const provider = { id: "7", displayName: "SSO", issuerUrl: "https://one.example.com" };
  useSSOProviders.mockReturnValue({ settings: {}, providers: [provider], testConnection });
  render(<SignInTab />);
  await click("button", "Test");
  expect(testConnection).toHaveBeenCalledWith({ id: "7" });
});

it("asks for neither a type nor an identifier", () => {
  const props = { callback: CALLBACK, onSave: vi.fn(), onTest: vi.fn(), onClose: vi.fn() };
  render(<SSOProviderModal {...props} />);
  expect(screen.queryByLabelText(/^Type/)).toBeNull();
  expect(screen.queryByLabelText(/^Identifier/)).toBeNull();
  expect(screen.getByRole("switch", { name: "Create accounts" })).not.toBeChecked();
  expect(screen.getByRole("switch", { name: "On" })).toBeChecked();
  expect(screen.getByLabelText(/^Scopes/)).toHaveValue("openid,profile,email");
});

it("asks for a secret that cannot be read any more", () => {
  const provider = { id: "7", displayName: "SSO", hasClientSecret: false };
  const props = { callback: CALLBACK, onSave: vi.fn(), onTest: vi.fn(), onClose: vi.fn() };
  render(<SSOProviderModal provider={provider} {...props} />);
  expect(screen.getByLabelText(/^Client secret/)).toBeRequired();
  expect(screen.getByText(/The saved one can’t be read any more/)).toBeInTheDocument();
});

it("says what each provider does", () => {
  const provider = { issuerUrl: "https://one.example.com", enabled: true, hasClientSecret: true };
  const providers = [
    { ...provider, id: "1", displayName: "One", autoRegister: true },
    { ...provider, id: "2", displayName: "Two", enabled: false },
    { ...provider, id: "3", displayName: "Three", hasClientSecret: false },
  ];
  useSSOProviders.mockReturnValue({ settings: {}, providers });
  render(<SignInTab />);
  for (const text of [
    "On",
    "Off",
    "Error",
    /New people get an account the first time they sign in/,
    /New people need an account first/,
    /Its client secret can’t be read any more. Press Edit and enter it again./,
  ])
    expect(screen.getByText(text)).toBeInTheDocument();
});

it("says how to begin without a provider", () => {
  tab(true);
  expect(screen.getByText(/such as Authentik, Keycloak or Okta/)).toBeInTheDocument();
});

it("says what removing a provider does", async () => {
  const none = "Nobody is connected to it. To pause it, turn it off in Edit.";
  for (const [counts, want] of [
    [{ connectedCount: 0, strandedCount: 0 }, none],
    [
      { connectedCount: 1, strandedCount: 1 },
      "1 person is connected. Their connection is deleted, and they sign in with their password or another provider. Their account stays. To pause it, turn it off in Edit.1 of them has no other way to sign in. Set a password for them in Users first.",
    ],
    [
      { connectedCount: 3, strandedCount: 0 },
      "3 people are connected. Their connections are deleted, and they sign in with their password or another provider. Their accounts stay. To pause it, turn it off in Edit.",
    ],
    [
      { connectedCount: 3, strandedCount: 2, passwordsWorkWithoutIt: false },
      "2 of them have no other way to sign in. Turn password sign-in on first",
    ],
  ]) {
    const deleteProvider = vi.fn(async () => {});
    useSSOProviders.mockReturnValue({
      settings: { allowLocalLogin: true },
      providers: [
        { id: "4", displayName: "Home", issuerUrl: "https://one.example.com", ...counts },
      ],
      deleteProvider,
    });
    const { unmount } = render(<SignInTab />);
    await click("button", "Remove");
    const question = screen.getByRole("dialog", { name: "Remove Home?" });
    expect(question.textContent).toContain(want);
    await act(async () =>
      fireEvent.click(within(question).getByRole("button", { name: "Remove provider" }))
    );
    expect(deleteProvider).toHaveBeenCalledWith("4");
    unmount();
  }
});
