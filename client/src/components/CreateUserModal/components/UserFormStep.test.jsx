import React from "react";
import { it, expect, vi } from "vitest";
import { render, screen } from "@testing-library/react";
import UserFormStep from "./UserFormStep";

it("labels its own fields while the sign-in form behind it has the same ones", () => {
  const nothing = vi.fn();
  render(
    <>
      <input id="username" />
      <input id="password" />
      <UserFormStep
        formData={{ username: "mine", email: "", password: "", confirmPassword: "" }}
        onChange={() => nothing}
        onSubmit={nothing}
        onBack={nothing}
        onCancel={nothing}
        loading={false}
        requiresCode
        currentStep="user_form"
      />
    </>
  );
  expect(screen.getByLabelText(/^Username/)).toHaveValue("mine");
  expect(screen.getByLabelText(/^Password/)).toHaveAttribute("autocomplete", "new-password");
});
