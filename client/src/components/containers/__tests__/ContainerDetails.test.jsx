import React from "react";
import { describe, it, expect, vi, beforeEach, afterEach } from "vitest";
import { renderHook, render, screen, fireEvent, waitFor, act } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { useContainerStars } from "../../../pages/ContainersPage/hooks/useContainerStars";
import { useContainersSearch } from "../../../pages/ContainersPage/hooks/useContainersSearch";
import SourcesSidebar from "../SourcesSidebar";
import SourceContainerCard from "../SourceContainerCard";
import ContainersTab from "../ContainersTab";
import { MemoryRouter } from "react-router-dom";
import ContainerDetails from "../ContainerDetails";
import TrackedAppCard from "../../TrackedAppCard";
import { graphqlClient } from "../../../graphql/client";

vi.mock("../../../graphql/client", () => ({
  graphqlClient: { query: vi.fn(), mutation: vi.fn() },
}));
const renderDetails = (props) =>
  render(<ContainerDetails container={container} {...props} />, { wrapper: MemoryRouter });
const container = {
  id: "docker-id",
  runnerId: 7,
  name: "web",
  image: "nginx:latest",
  currentVersion: "latest",
  newVersion: "latest",
};
const cardProps = {
  container,
  isPortainer: false,
  selected: false,
  upgrading: false,
  showUpdates: false,
  onToggleSelect: vi.fn(),
  onUpgrade: vi.fn(),
  onOpenDetails: vi.fn(),
};

beforeEach(() => vi.clearAllMocks());
afterEach(() => {
  vi.useRealTimers();
  vi.unstubAllGlobals();
});

describe("restored Container Details", () => {
  it.each(["all", "updates", "current"])("passes the details action through the %s tab", (view) => {
    const onOpenDetails = vi.fn();
    const item = { ...container, runnerName: "host", hasUpdate: view !== "current" };
    render(
      <ContainersTab
        groupedStacks={[{ stackName: "frontend", groupKey: "7:frontend", containers: [item] }]}
        isLoading={false}
        hasData
        showAll={view === "all"}
        showUpdates={view === "updates"}
        dockerHubDataPulled
        lastPullTime={null}
        collapsedStacks={new Set()}
        selectedContainers={new Set()}
        upgrading={{}}
        isPortainerContainer={() => false}
        onToggleStack={vi.fn()}
        onToggleSelect={vi.fn()}
        onUpgrade={vi.fn()}
        onOpenDetails={onOpenDetails}
      />
    );
    fireEvent.click(screen.getByRole("button", { name: "Open container details for web" }));
    expect(onOpenDetails).toHaveBeenCalledWith(item);
  });

  it.each([
    { showUpdates: false },
    { showUpdates: true },
    { showUpdates: true, upgrading: true },
    { showUpdates: true, isPortainer: true },
  ])("name opens inspection independently of upgrade eligibility: %j", (overrides) => {
    render(<SourceContainerCard {...cardProps} {...overrides} />);
    fireEvent.click(screen.getByRole("button", { name: "Open container details for web" }));
    expect(cardProps.onOpenDetails).toHaveBeenCalledWith(container);
    expect(cardProps.onUpgrade).not.toHaveBeenCalled();
  });

  it("keyboard name activation opens details, while the card body opens upgrade confirmation", async () => {
    render(<SourceContainerCard {...cardProps} showUpdates />);
    screen.getByRole("button", { name: "Open container details for web" }).focus();
    await userEvent.keyboard("{Enter}");
    expect(cardProps.onOpenDetails).toHaveBeenCalledTimes(1);
    fireEvent.click(screen.getByRole("article"));
    expect(cardProps.onUpgrade).toHaveBeenCalledWith(container);
  });

  it("loads full deployed and registry SHAs for the selected runner", async () => {
    const oldSha = `sha256:${"a".repeat(64)}`;
    const newSha = `sha256:${"b".repeat(64)}`;
    graphqlClient.query.mockReturnValue({
      toPromise: async () => ({
        data: {
          containerDetails: {
            container: { container_name: "web" },
            repoDigests: [`nginx@${oldSha}`],
            currentDigest: oldSha,
            latestDigest: newSha,
            upgradeHistory: [],
          },
        },
      }),
    });
    renderDetails();
    expect(await screen.findByText(`nginx@${oldSha}`)).toBeInTheDocument();
    expect(screen.getByText(newSha)).toBeInTheDocument();
    expect(graphqlClient.query).toHaveBeenCalledWith(expect.any(String), {
      containerId: "docker-id",
      runnerId: "7",
    });
    expect(screen.getByRole("heading", { name: "web" })).toBeInTheDocument();
  });

  it("reports failed reads and allows retry instead of showing missing SHA values", async () => {
    graphqlClient.query.mockReturnValueOnce({
      toPromise: async () => ({ error: new Error("Runner unavailable") }),
    });
    graphqlClient.query.mockReturnValueOnce({
      toPromise: async () => ({
        data: { containerDetails: { currentDigest: "sha256:recovered", upgradeHistory: [] } },
      }),
    });
    renderDetails();
    expect(await screen.findByRole("alert")).toHaveTextContent("Runner unavailable");
    fireEvent.click(screen.getByRole("button", { name: "Refresh" }));
    expect(await screen.findByText("sha256:recovered")).toBeInTheDocument();
    await waitFor(() => expect(screen.queryByRole("alert")).not.toBeInTheDocument());
  });
});

it("tracked apps still open the editor on hold without also upgrading", () => {
  vi.useFakeTimers();
  const onEdit = vi.fn(),
    onUpgrade = vi.fn();
  const image = {
    id: 1,
    name: "app",
    source_type: "docker",
    image_name: "nginx",
    has_update: true,
    latest_version: "2",
  };
  render(<TrackedAppCard image={image} onEdit={onEdit} onUpgrade={onUpgrade} />);
  const card = screen.getByRole("button", { name: "Mark app as upgraded" });
  fireEvent.pointerDown(card, { button: 0 });
  act(() => vi.advanceTimersByTime(500));
  fireEvent.pointerUp(card);
  fireEvent.click(card);
  expect(onEdit).toHaveBeenCalledWith(image);
  expect(onUpgrade).not.toHaveBeenCalled();
  expect(screen.getByRole("button", { name: "Edit app" })).toBeInTheDocument();
});

it("stars survive recreation and filter by runner without opening an upgrade", () => {
  const storage = new Map([["username", "alice"]]);
  vi.stubGlobal("localStorage", {
    getItem: (key) => storage.get(key),
    setItem: (key, value) => storage.set(key, value),
  });
  const stars = renderHook(useContainerStars);
  render(
    <SourceContainerCard
      {...cardProps}
      showUpdates
      onToggleStar={stars.result.current.toggleStar}
    />
  );
  fireEvent.click(screen.getByRole("button", { name: "Star web" }));
  expect(cardProps.onUpgrade).not.toHaveBeenCalled();
  stars.unmount();
  const restored = renderHook(useContainerStars);
  const replacement = { ...container, id: "new" };
  const stacks = [{ containers: [replacement, { ...container, runnerId: 8 }] }];
  const search = renderHook(() =>
    useContainersSearch(stacks, new Set(), restored.result.current.isStarred)
  );
  expect(search.result.current.filteredGroupedStacks[0].containers).toEqual([replacement]);
  act(() => restored.result.current.toggleStar(replacement));
  expect(restored.result.current.isStarred(container)).toBe(false);
});

it("starts in place and offers repull separately on the container page", async () => {
  const details = (state) => ({
    toPromise: async () => ({ data: { containerDetails: { container: { state } } } }),
  });
  graphqlClient.query.mockReturnValueOnce(details("exited")).mockReturnValue(details("running"));
  graphqlClient.mutation.mockReturnValue({
    toPromise: async () => ({ data: { startContainer: { success: true } } }),
  });
  const onRepull = vi.fn(),
    onStarted = vi.fn();
  renderDetails({ onStarted, onRepull });
  const start = await screen.findByRole("button", { name: "Start" });
  await waitFor(() => expect(start).toBeEnabled());
  fireEvent.click(start);
  expect(await screen.findByText("Running", { selector: "span" })).toBeInTheDocument();
  expect(screen.queryByRole("button", { name: "Start" })).not.toBeInTheDocument();
  expect(graphqlClient.mutation).toHaveBeenCalledWith(expect.stringContaining("startContainer"), {
    containerId: container.id,
    runnerId: "7",
  });
  expect(onStarted).toHaveBeenCalledOnce();
  expect(onRepull).not.toHaveBeenCalled();
  fireEvent.click(screen.getByRole("button", { name: "Pull and recreate" }));
  expect(onRepull).toHaveBeenCalledOnce();
});

it("places Starred after History and lets All clear the filter", () => {
  const change = vi.fn();
  render(
    <SourcesSidebar
      sourceInstances={[]}
      contentTab="starred"
      onContentTabChange={change}
      selectedSourceInstances={new Set()}
      onSelectedSourceInstancesChange={vi.fn()}
      selectedImageSourceFilters={new Set()}
      onSelectedImageSourceFiltersChange={vi.fn()}
    />
  );
  const buttons = screen.getAllByRole("button");
  expect(buttons.slice(0, 6).map((button) => button.textContent)).toEqual([
    "Updates",
    "All",
    "Up to date",
    "Unused",
    "History",
    "Starred",
  ]);
  expect(buttons[5]).toHaveAttribute("aria-current", "page");
  fireEvent.click(buttons[5]);
  expect(change).toHaveBeenLastCalledWith("starred");
  fireEvent.click(buttons[1]);
  expect(change).toHaveBeenLastCalledWith("all");
});

it("shows a failed update of this container where it was started", async () => {
  const onDismissUpgrade = vi.fn();
  renderDetails({
    onRepull: vi.fn(),
    onDismissUpgrade,
    upgrades: [
      { key: "u1", container: { name: "web" }, status: "error", errorMessage: "No space left" },
    ],
  });
  expect(await screen.findByText("No space left")).toBeTruthy();
  fireEvent.click(screen.getByRole("button", { name: "Dismiss web" }));
  expect(onDismissUpgrade).toHaveBeenCalledWith("u1");
});
