import React from "react";
import PropTypes from "prop-types";
import { formatDate } from "../../utils/batchFormatters";
import Button from "./Button";
import StatusBadge from "./StatusBadge";
import styles from "./ConnectionsTable.module.css";

/** The single sign-on providers of one account, each with its own Disconnect. */
export default function ConnectionsTable({ connections, disabled = false, onDisconnect }) {
  return (
    <table className={styles.table} aria-label="Single sign-on">
      <thead>
        <tr>
          <th>Provider</th>
          <th>Connected</th>
          <th>Last used</th>
          <th>
            <span className={styles.hidden}>Disconnect</span>
          </th>
        </tr>
      </thead>
      <tbody>
        {connections.map((connection) => (
          <tr key={connection.provider}>
            <td data-label="Provider" className={styles.name}>
              <span>
                {connection.displayName}
                {!connection.enabled && <StatusBadge>Off</StatusBadge>}
              </span>
            </td>
            <td data-label="Connected">
              {connection.connectedAt
                ? formatDate(connection.connectedAt)
                : "Before this was recorded"}
            </td>
            <td data-label="Last used">
              {connection.lastUsedAt ? formatDate(connection.lastUsedAt) : "Not yet"}
            </td>
            <td className={styles.action}>
              <Button
                variant="outline"
                size="sm"
                disabled={disabled}
                aria-label={`Disconnect ${connection.displayName}`}
                onClick={() => onDisconnect(connection)}
              >
                Disconnect
              </Button>
            </td>
          </tr>
        ))}
      </tbody>
    </table>
  );
}

ConnectionsTable.propTypes = {
  connections: PropTypes.arrayOf(
    PropTypes.shape({
      provider: PropTypes.string.isRequired,
      displayName: PropTypes.string.isRequired,
      enabled: PropTypes.bool,
      connectedAt: PropTypes.string,
      lastUsedAt: PropTypes.string,
    })
  ).isRequired,
  disabled: PropTypes.bool,
  onDisconnect: PropTypes.func.isRequired,
};
