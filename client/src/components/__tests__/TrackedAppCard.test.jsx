import React from "react";
import { readFileSync } from "fs";
import { resolve } from "path";
import { it, expect, vi } from "vitest";
import { fireEvent, render, screen } from "@testing-library/react";
import TrackedAppCard from "../TrackedAppCard";

it("always shows Edit", () => {
  const onEdit = vi.fn();
  const image = { id: 1, name: "Traefik", current_version: "1.0" };
  render(<TrackedAppCard image={image} onEdit={onEdit} onUpgrade={vi.fn()} />);
  fireEvent.click(screen.getByRole("button", { name: "Edit Traefik" }));
  expect(onEdit).toHaveBeenCalledWith(image);
  const css = readFileSync(resolve("src/components/TrackedAppCard.module.css"), "utf8");
  expect(css).not.toMatch(/\.editButton[^{]*focus-visible/);
});
