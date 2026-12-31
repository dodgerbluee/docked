import { toast } from "../../../utils/toast";

/**
 * Error handling utilities for container operations
 */

/**
 * Format error message from API response
 * @param {Error} err - Error object
 * @returns {string} Formatted error message
 */
export const formatContainerError = (err) => {
  return err.response?.data?.error || err.message || "Unknown error occurred";
};

/**
 * Show an error toast for container operation
 * @param {string} operation - Operation name (e.g., "upgrade", "delete")
 * @param {string} containerName - Container name
 * @param {Error} err - Error object
 */
export const showContainerError = (operation, containerName, err) => {
  const errorMessage = formatContainerError(err);
  toast.error(`Could not ${operation} ${containerName}: ${errorMessage}`);
  console.error(`Error ${operation} container:`, err);
};
