import React from "react";
import { act, renderHook } from "@testing-library/react";
import { MemoryRouter, useLocation } from "react-router-dom";
import { describe, expect, it } from "vitest";
import { containerPath, containersPath, pageForPath } from "../../constants/routes";
import { useTabState } from "../useTabState";

const at = (path) =>
  renderHook(() => ({ ...useTabState(), location: useLocation() }), {
    wrapper: ({ children }) => <MemoryRouter initialEntries={[path]}>{children}</MemoryRouter>,
  }).result;

describe("useTabState", () => {
  it("reads the page and the view from the address", () => {
    const state = at("/containers?view=history");
    expect(state.current.activeTab).toBe("containers");
    expect(state.current.contentTab).toBe("history");
  });

  it("falls back to the default view for an unknown one", () => {
    expect(at("/containers?view=nope").current.contentTab).toBe("updates");
  });

  it("keeps the view while another page is open", () => {
    const state = at("/containers?view=all");
    act(() => state.current.setActiveTab("summary"));
    expect(state.current.location.pathname).toBe("/");
    act(() => state.current.setActiveTab("containers"));
    expect(state.current.location.search).toBe("?view=all");
  });

  it("opens a page and a view in one step, in either order", () => {
    const state = at("/");
    act(() => {
      state.current.setContentTab("unused");
      state.current.setActiveTab("containers");
    });
    expect(state.current.location.search).toBe("?view=unused");
  });
});

describe("routes", () => {
  it("knows which page an address belongs to", () => {
    expect(pageForPath("/settings/account")).toBe("settings");
    expect(pageForPath("/nope")).toBeNull();
    expect(containersPath("updates")).toBe("/containers");
  });

  it("escapes names in a container's address", () => {
    expect(containerPath({ runnerId: 1, name: "a/b" })).toBe("/containers/1/a%2Fb");
  });
});
