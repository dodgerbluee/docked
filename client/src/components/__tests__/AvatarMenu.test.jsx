import React from "react";
import { fireEvent, render, screen } from "@testing-library/react";
import { MemoryRouter } from "react-router-dom";
import { describe, expect, it, vi } from "vitest";
import AvatarMenu from "../Header/AvatarMenu";

const open = (props) => {
  render(
    <MemoryRouter>
      <AvatarMenu
        username="robin"
        darkMode={false}
        version="3.32.0"
        onThemeToggle={vi.fn()}
        onLogout={vi.fn()}
        {...props}
      />
    </MemoryRouter>
  );
  fireEvent.click(screen.getByRole("button", { name: "Account menu" }));
};

describe("AvatarMenu", () => {
  it("shows the release number last, linked to the releases page", () => {
    open();
    const link = screen.getByRole("link", { name: "Version 3.32.0" });
    expect(link.getAttribute("href")).toBe("https://github.com/dodgerbluee/docked/releases");
    expect(link.parentElement.lastElementChild).toBe(link);
  });

  it("shows the username and role beside the avatar", () => {
    open({ name: "Robin Example", userRole: "Administrator" });
    const button = screen.getByRole("button", { name: "Account menu" });
    expect(button.textContent).toContain("robin");
    expect(button.textContent).toContain("Administrator");
    expect(button.textContent).not.toContain("Robin Example");
  });

  it("offers Admin to instance admins only", () => {
    open();
    expect(screen.getByRole("link", { name: "Settings" })).toBeTruthy();
    expect(screen.queryByRole("link", { name: "Admin" })).toBeNull();
  });

  it("closes on Escape and gives the focus back", () => {
    open({ instanceAdmin: true });
    expect(screen.getByRole("link", { name: "Admin" })).toBeTruthy();
    fireEvent.keyDown(document, { key: "Escape" });
    expect(screen.queryByRole("link", { name: "Admin" })).toBeNull();
    expect(document.activeElement).toBe(screen.getByRole("button", { name: "Account menu" }));
  });
});
