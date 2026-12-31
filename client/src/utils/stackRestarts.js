// The server compares names without their leading slash.
const running = (container) =>
  container.state ? container.state === "running" : /^up\b/i.test(container.status || "");

/**
 * The other running containers of a stack that Docked restarts after an
 * upgrade, by name. One that borrows a network does not set off a restart.
 */
export function alsoRestarted(upgraded, containers) {
  const ids = new Set(upgraded.map((c) => c.id));
  const stacks = new Set(
    upgraded
      .filter((c) => c.stackName && !c.usesNetworkMode)
      .map((c) => `${c.runnerId}|${c.stackName}`)
  );
  return containers
    .filter((c) => !ids.has(c.id) && running(c) && stacks.has(`${c.runnerId}|${c.stackName}`))
    .map((c) => c.name)
    .sort((a, b) => a.localeCompare(b));
}
