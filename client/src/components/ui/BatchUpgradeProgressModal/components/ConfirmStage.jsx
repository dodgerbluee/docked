/**
 * Confirmation stage component
 */

import React from "react";
import PropTypes from "prop-types";
import ModalActions from "../../ModalActions";
import StackRestarts from "../../StackRestarts";
import styles from "../../BatchUpgradeProgressModal.module.css";

/**
 * Confirmation stage component
 * @param {Object} props
 * @param {Array} props.containers - Containers array
 * @param {Array} props.allContainers - Every container, to name the ones that restart too
 * @param {Function} props.onConfirm - Confirm handler
 */
const ConfirmStage = ({ containers, allContainers = [], onConfirm }) => {
  return (
    <div className={styles.confirmStage}>
      <p className={styles.message}>
        Each container is stopped, removed and created again from its newest image, several at a
        time. They are offline for a moment. Their volumes and settings stay.
      </p>
      <div className={styles.containerList}>
        <div className={styles.containerGrid}>
          {containers.slice(0, 8).map((container) => (
            <div key={container.id} className={styles.containerBadge}>
              <span className={styles.containerBadgeName}>{container.name}</span>
            </div>
          ))}
        </div>
        {containers.length > 8 && (
          <div className={styles.containerMore}>
            +{containers.length - 8} more container{containers.length - 8 !== 1 ? "s" : ""}
          </div>
        )}
      </div>
      <StackRestarts upgraded={containers} containers={allContainers} className={styles.message} />
      <ModalActions onSubmit={onConfirm} submitLabel="Upgrade" />
    </div>
  );
};

ConfirmStage.propTypes = {
  containers: PropTypes.arrayOf(PropTypes.object).isRequired,
  allContainers: PropTypes.arrayOf(PropTypes.object),
  onConfirm: PropTypes.func.isRequired,
};

export default ConfirmStage;
