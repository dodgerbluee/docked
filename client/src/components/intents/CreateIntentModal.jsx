/**
 * CreateIntentModal Component
 * Modal wrapper for creating/editing intents
 */

import React, { useState, useCallback } from "react";
import PropTypes from "prop-types";
import Modal from "../ui/Modal";
import AppIntentForm from "./AppIntentForm";
import styles from "./AppIntent.module.css";
import IntentForm from "./IntentForm";

function CreateIntentModal({
  isOpen,
  onClose,
  onSubmit,
  initialData,
  containers = [],
  sourceInstances = [],
  runners = [],
}) {
  const [isSubmitting, setIsSubmitting] = useState(false);
  const isEditing = !!initialData?.id;

  const handleSubmit = useCallback(
    async (formData) => {
      setIsSubmitting(true);
      try {
        const result = await onSubmit(formData);
        if (result?.success) {
          onClose();
          return result;
        }
        return result;
      } finally {
        setIsSubmitting(false);
      }
    },
    [onSubmit, onClose]
  );

  const [apps, setApps] = useState(false);
  if (!isOpen) return null;
  const showApps = !!initialData?.appPolicy || (!isEditing && apps);
  return (
    <Modal
      isOpen={isOpen}
      onClose={onClose}
      title={isEditing ? "Edit Intent" : "Create Intent"}
      size={showApps ? "xl" : "lg"}
      fullScreenMobile
    >
      {!initialData && (
        <div className={styles.segment}>
          <button aria-pressed={!showApps} onClick={() => setApps(false)}>
            Containers
          </button>
          <button aria-pressed={showApps} onClick={() => setApps(true)}>
            Apps
          </button>
        </div>
      )}
      {showApps ? (
        <AppIntentForm
          initialData={initialData}
          onSubmit={handleSubmit}
          onCancel={onClose}
          isSubmitting={isSubmitting}
        />
      ) : (
        <IntentForm
          initialData={initialData}
          onSubmit={handleSubmit}
          onCancel={onClose}
          isSubmitting={isSubmitting}
          containers={containers}
          sourceInstances={sourceInstances}
          runners={runners}
        />
      )}
    </Modal>
  );
}

CreateIntentModal.propTypes = {
  isOpen: PropTypes.bool.isRequired,
  onClose: PropTypes.func.isRequired,
  onSubmit: PropTypes.func.isRequired,
  initialData: PropTypes.object,
  containers: PropTypes.array,
  sourceInstances: PropTypes.array,
  runners: PropTypes.array,
};

export default CreateIntentModal;
