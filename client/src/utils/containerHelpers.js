/**
 * Utility functions for container operations
 */

import { computeHasUpdate } from "./containerUpdateHelpers";

/**
 * Check if a container is the Portainer application itself.
 * This is a functional check (detects the actual Portainer Docker image),
 * NOT a branding reference.
 * @param {Object} container - Container object
 * @returns {boolean} - True if container is Portainer
 */
export const isPortainerContainer = (container) => {
  const imageName = container.image?.toLowerCase() || "";
  const containerName = container.name?.toLowerCase() || "";
  return imageName.includes("portainer") || containerName.includes("portainer");
};

/**
 * Selection identity for a container row.
 *
 * The bare Docker container ID is NOT unique across sources: the schema keys
 * containers on (docker_container_id, runner_id), so the same ID can be
 * reported by two included runners. Keying selection on the ID alone selected
 * both rows while the Set counted one, and a batch then acted on a container
 * the user never selected. Every selection read and write must use this key.
 *
 * @param {Object} container - Container row
 * @returns {string} - Runner-qualified selection key
 */
export const getContainerKey = (container) =>
  `${container?.runnerId ?? container?.endpointId ?? ""}|${container?.id ?? ""}`;

/**
 * Build containersBySource map for rendering
 * @param {Array} containers - Array of container objects
 * @returns {Object} - Map of containers grouped by source (instance URL or runner ID)
 */
export const buildContainersBySource = (containers) => {
  return containers.reduce((acc, container) => {
    let key, name;
    key = `runner:${container.runnerId}`;
    name = container.runnerName || "Runner";

    if (!acc[key]) {
      acc[key] = {
        name,
        url: key,
        isRunner: container.source === "runner",
        runnerId: container.runnerId || null,
        containers: [],
        withUpdates: [],
        upToDate: [],
      };
    }
    acc[key].containers.push(container);
    // Compute hasUpdate on-the-fly
    if (computeHasUpdate(container)) {
      acc[key].withUpdates.push(container);
    } else if (!container.registryPending) {
      acc[key].upToDate.push(container);
    }
    return acc;
  }, {});
};
