/**
 * Import Users Modal (Refactored)
 * Modal for importing users from a JSON file with multi-step verification and credential collection
 * Refactored to use extracted hooks and components for better maintainability
 */

import React, { useMemo, useCallback, useEffect, useRef } from "react";
import PropTypes from "prop-types";
import Modal from "./ui/Modal";
import { useModal } from "../contexts/ModalContext";
import Button from "./ui/Button";
import Alert from "./ui/Alert";
import Input from "./ui/Input";
import FileUploadStep from "./ImportUsersModal/FileUploadStep";
import StepRenderer from "./ImportUsersModal/StepRenderer";
import { graphqlClient } from "../graphql/client";
import { getSessionGeneration, isSessionStale } from "../utils/cacheRegistry";
import { USER_EXISTS_QUERY } from "../graphql/queries";
import { parseUserImportFile, isInstanceAdmin } from "./ImportUsersModal/utils/userImportParsers";
import {
  initializeUserCredentials,
  calculateUserSteps,
} from "./ImportUsersModal/utils/credentialInitializers";
import { useUserImportState } from "./ImportUsersModal/hooks/useUserImportState";
import { useInstanceAdminToken } from "./ImportUsersModal/hooks/useInstanceAdminToken";
import { useCredentialValidation } from "./ImportUsersModal/hooks/useCredentialValidation";
import { useUserCreation } from "./ImportUsersModal/hooks/useUserCreation";
import { useImportFlow } from "./ImportUsersModal/hooks/useImportFlow";
import styles from "./ImportUsersModal.module.css";

// Step types
const STEP_TYPES = {
  INSTANCE_ADMIN_VERIFICATION: "instance_admin_verification",
  PASSWORD: "password",
  DOCKERHUB: "dockerhub",
  DISCORD: "discord",
};

function CancelButton() {
  const { requestClose, isBusy } = useModal();
  return (
    <Button variant="outline" onClick={requestClose} disabled={isBusy}>
      Cancel
    </Button>
  );
}

function ImportUsersModal({ isOpen, onClose, onSuccess }) {
  // Use custom hook for all state management
  const state = useUserImportState(isOpen);

  const {
    file,
    setFile,
    usersData,
    setUsersData,
    error,
    setError,
    loading,
    setLoading,
    importing,
    setImporting,
    currentUserIndex,
    setCurrentUserIndex,
    currentStepIndex,
    setCurrentStepIndex,
    importStarted,
    setImportStarted,
    userPasswords,
    setUserPasswords,
    userPasswordConfirms,
    setUserPasswordConfirms,
    userCredentials,
    setUserCredentials,
    userSkippedSteps,
    setUserSkippedSteps,
    userStepErrors,
    setUserStepErrors,
    verificationStatus,
    setVerificationStatus,
    verifying,
    setVerifying,
    regenerating,
    setRegenerating,
    generating,
    setGenerating,
    verificationTokens,
    setVerificationTokens,
    verificationInputTokens,
    setVerificationInputTokens,
    ownPassword,
    setOwnPassword,
    importedUsers,
    setImportedUsers,
    importErrors,
    setImportErrors,
    fileInputRef,
  } = state;

  // Reads a file's contents asynchronously, so an older selection can finish
  // after a newer one. Each selection takes the next ticket and only the
  // current ticket is allowed to publish parsed users.
  const readTicket = useRef(0);

  // Use hooks for business logic
  const { handleGenerateToken, handleRegenerateToken, handleVerifyToken } = useInstanceAdminToken({
    setGenerating,
    setRegenerating,
    setVerifying,
    setVerificationStatus,
    setVerificationTokens,
    setUserStepErrors,
    setError,
    importedUsers,
  });

  // Calculate steps needed for current user (must be before currentStepType)
  const currentUserSteps = useMemo(() => {
    if (!usersData || currentUserIndex >= usersData.users.length) return [];

    const user = usersData.users[currentUserIndex];
    const isInstanceAdminUser = isInstanceAdmin(user);

    // Use calculateUserSteps to filter out steps that don't have data
    return calculateUserSteps(user, isInstanceAdminUser);
  }, [usersData, currentUserIndex]);

  // Calculate current step type
  const currentStepType = useMemo(() => {
    if (!usersData || currentUserIndex >= usersData.users.length) return null;
    return currentUserSteps[currentStepIndex];
  }, [usersData, currentUserIndex, currentStepIndex, currentUserSteps]);

  // Calculate these values before using them in hooks
  const currentUser = usersData?.users[currentUserIndex];
  const totalUsers = usersData?.users.length || 0;
  const totalStepsForCurrentUser = currentUserSteps.length;

  const { validateCurrentStep, validateCredentialsStep } = useCredentialValidation({
    currentUser,
    currentStepType,
    userPasswords,
    userPasswordConfirms,
    userCredentials,
    userSkippedSteps,
    setUserStepErrors,
    setError,
    setLoading,
  });

  const { createUserWithConfig } = useUserCreation({
    currentUser,
    userPasswords,
    userCredentials,
    userSkippedSteps,
    verificationStatus,
    verificationInputTokens,
    ownPassword,
    setImporting,
    setError,
    setImportedUsers,
    setImportErrors,
    setVerificationTokens,
  });

  // Use import flow hook for navigation logic
  const { handleNext, handleSkip, handleSkipUser, handleBack } = useImportFlow({
    currentUser,
    currentStepType,
    currentStepIndex,
    totalStepsForCurrentUser,
    currentUserIndex,
    totalUsers,
    usersData,
    userSkippedSteps,
    verificationInputTokens,
    handleVerifyToken,
    validateCurrentStep,
    validateCredentialsStep,
    createUserWithConfig,
    setLoading,
    setError,
    setUserStepErrors,
    setUserSkippedSteps,
    setCurrentStepIndex,
    setCurrentUserIndex,
    setUserCredentials,
    importedUsers,
    importErrors,
    setImportErrors,
    onSuccess,
  });

  // Auto-advance if current step has no data (shouldn't happen if calculateUserSteps works correctly, but safety check)
  useEffect(() => {
    if (!importStarted || importing || loading || !currentStepType || !currentUser) return;

    // Check if current step should be skipped (no data) - this is a safety check
    const shouldSkipStep =
      (currentStepType === STEP_TYPES.DOCKERHUB &&
        (!currentUser.dockerHubCredentials ||
          (!currentUser.dockerHubCredentials.username &&
            !currentUser.dockerHubCredentials.token))) ||
      (currentStepType === STEP_TYPES.DISCORD &&
        (!currentUser.discordWebhooks || currentUser.discordWebhooks.length === 0));

    if (shouldSkipStep) {
      // Auto-advance to next step
      if (currentStepIndex < totalStepsForCurrentUser - 1) {
        setCurrentStepIndex(currentStepIndex + 1);
      } else {
        // Last step - advance flow (will create user or move to next user)
        handleNext();
      }
    }
  }, [
    currentStepType,
    currentUser,
    currentStepIndex,
    totalStepsForCurrentUser,
    importStarted,
    importing,
    loading,
    setCurrentStepIndex,
    handleNext,
  ]);

  // Handle file change
  const handleFileChange = useCallback(
    async (e) => {
      const selectedFile = e.target.files[0];
      if (selectedFile) {
        if (selectedFile.type !== "application/json" && !selectedFile.name.endsWith(".json")) {
          setError("Please select a JSON file");
          return;
        }
        setFile(selectedFile);
        // The parsed list has to go with the file it came from. Leaving the
        // previous file's data in place kept "Start Import" enabled and sent
        // the old file after a new one failed to parse.
        setUsersData(null);
        setImportErrors([]);
        setError("");
        setLoading(true);

        const ticket = ++readTicket.current;
        const reader = new FileReader();
        reader.onload = async (e) => {
          if (ticket !== readTicket.current) return;
          try {
            const result = parseUserImportFile(e.target.result);
            if (result.success) {
              // Check for existing users (public graph query, works pre-auth)
              const existingUsers = [];
              const validUsers = [];
              const preImportErrors = [];

              // One generation for the whole pre-flight loop: the state
              // writes below belong to the session that started the checks.
              const generation = getSessionGeneration();

              for (const user of result.data.users) {
                if (!user || !user.username) continue;
                if (isSessionStale(generation)) {
                  // Session ended mid-loop: drop the partial results.
                  return;
                }

                try {
                  const { data, error: gqlError } = await graphqlClient
                    .query(USER_EXISTS_QUERY, { username: user.username })
                    .toPromise();

                  if (gqlError) {
                    console.warn(`Error checking if user ${user.username} exists:`, gqlError);
                    // Keep the user (the server still enforces uniqueness), but
                    // say so: silently classifying an unknown as "new" made the
                    // pre-flight summary claim a clean import that then failed.
                    validUsers.push(user);
                    preImportErrors.push(
                      `Could not check whether "${user.username}" already exists`
                    );
                  } else if (data?.userExists) {
                    existingUsers.push(user.username);
                    preImportErrors.push(`User "${user.username}" already exists`);
                  } else {
                    validUsers.push(user);
                  }
                } catch (err) {
                  console.warn(`Error checking if user ${user.username} exists:`, err);
                  // If check fails, include the user
                  validUsers.push(user);
                  preImportErrors.push(`Could not check whether "${user.username}" already exists`);
                }
              }

              // Update usersData with only valid users
              const filteredUsersData = {
                ...result.data,
                users: validUsers,
              };

              // Recalculate instanceAdminUsers for filtered list
              filteredUsersData.instanceAdminUsers = validUsers.filter((user) => {
                return user.instanceAdmin !== undefined
                  ? user.instanceAdmin
                  : user.instance_admin === true || user.instance_admin === 1;
              });

              // A newer selection may have replaced this one while the
              // pre-flight checks were in flight; only the current read may
              // publish.
              if (ticket !== readTicket.current) return;
              setUsersData(filteredUsersData);
              setImportErrors(preImportErrors);
            } else {
              if (ticket !== readTicket.current) return;
              setError(result.error);
            }
          } catch (err) {
            console.error("Error processing file:", err);
            if (ticket === readTicket.current) setError("Failed to process file");
          } finally {
            if (ticket === readTicket.current) setLoading(false);
          }
        };
        reader.onerror = () => {
          if (ticket !== readTicket.current) return;
          setError("Failed to read file");
          setLoading(false);
        };
        reader.readAsText(selectedFile);
      }
      if (fileInputRef.current) {
        fileInputRef.current.value = "";
      }
    },
    [setFile, setError, setUsersData, setImportErrors, setLoading, fileInputRef]
  );

  const handleFileButtonClick = useCallback(() => {
    fileInputRef.current?.click();
  }, [fileInputRef]);

  // Start import process
  const handleStartImport = useCallback(async () => {
    if (!usersData) {
      setError("Please select a valid JSON file with users");
      return;
    }

    // If no users remain (all were skipped), just show success message
    if (usersData.users.length === 0) {
      const message =
        importErrors.length > 0
          ? `No users were imported. ${importErrors.length} user(s) already exist.`
          : "No users to import.";
      onSuccess(message);
      return;
    }

    setImportStarted(true);
    setError("");
    // Clear pre-import errors (they're already shown in the file upload step)
    setImportErrors([]);

    // Set the first user (users have already been filtered)
    setCurrentUserIndex(0);
    setCurrentStepIndex(0);
    const firstUser = usersData.users[0];
    const credentials = initializeUserCredentials(firstUser);
    setUserCredentials((prev) => ({
      ...prev,
      [firstUser.username]: credentials,
    }));
  }, [
    usersData,
    setImportStarted,
    setCurrentUserIndex,
    setCurrentStepIndex,
    setError,
    setUserCredentials,
    setImportErrors,
    importErrors,
    onSuccess,
  ]);

  // Update password for current user
  const handlePasswordChange = useCallback(
    (password) => {
      if (!currentUser) return;
      setUserPasswords((prev) => ({ ...prev, [currentUser.username]: password }));
      setUserStepErrors((prev) => {
        const updated = { ...prev };
        if (updated[currentUser.username]) {
          delete updated[currentUser.username].password;
        }
        return updated;
      });
    },
    [currentUser, setUserPasswords, setUserStepErrors]
  );

  // Update password confirmation for current user. Kept in the flow's state
  // (not the step component) so validateCurrentStep can refuse a mismatch
  // instead of creating the user with a mistyped password.
  const handleConfirmPasswordChange = useCallback(
    (confirmPassword) => {
      if (!currentUser) return;
      setUserPasswordConfirms((prev) => ({ ...prev, [currentUser.username]: confirmPassword }));
      setUserStepErrors((prev) => {
        const updated = { ...prev };
        if (updated[currentUser.username]) {
          delete updated[currentUser.username].confirmPassword;
        }
        return updated;
      });
    },
    [currentUser, setUserPasswordConfirms, setUserStepErrors]
  );

  // Update credential for current user (generic)
  const handleCredentialUpdate = useCallback(
    (updateFn) => {
      if (!currentUser) return;
      const username = currentUser.username;
      setUserCredentials((prev) => {
        const userCreds = prev[username] || {};
        const updated = updateFn(userCreds);
        return { ...prev, [username]: updated };
      });
      setUserStepErrors((prev) => {
        const updated = { ...prev };
        if (updated[username]) {
          Object.keys(updated[username]).forEach((key) => {
            if (key.startsWith(currentStepType)) {
              delete updated[username][key];
            }
          });
        }
        return updated;
      });
    },
    [currentUser, currentStepType, setUserCredentials, setUserStepErrors]
  );

  // Update credential for current user (wrapper for Discord step)
  const handleDiscordCredentialUpdate = useCallback(
    (index, field, value) => {
      handleCredentialUpdate((prev) => {
        const discord = prev.discordWebhooks || [];
        const updated = [...discord];
        if (!updated[index]) {
          updated[index] = { webhookUrl: "" };
        }
        updated[index][field] = value;
        return { ...prev, discordWebhooks: updated };
      });
    },
    [handleCredentialUpdate]
  );

  // Handle token change
  const handleTokenChange = useCallback(
    (username, token) => {
      setVerificationInputTokens((prev) => ({ ...prev, [username]: token }));
    },
    [setVerificationInputTokens]
  );

  const handleClose = useCallback(() => {
    // If users were imported, show success message before closing
    if (importedUsers.length > 0) {
      const message = `Successfully imported ${importedUsers.length} user(s)`;
      onSuccess(message);
    }
    onClose();
  }, [onClose, onSuccess, importedUsers]);

  // If on file selection step (before import has started)
  if (!importStarted && currentUserIndex === 0 && currentStepIndex === 0 && !importing) {
    return (
      <Modal isOpen={isOpen} onClose={handleClose} title="Import users" size="md" isBusy={loading}>
        <FileUploadStep
          file={file}
          usersData={usersData}
          preImportErrors={importErrors}
          error={error}
          loading={loading}
          fileInputRef={fileInputRef}
          onFileChange={handleFileChange}
          onFileButtonClick={handleFileButtonClick}
          onStartImport={handleStartImport}
        />
      </Modal>
    );
  }

  // Import flow - show current user's current step
  const getStepTitle = () => {
    if (!currentUser) return "Import users";

    const stepNames = {
      [STEP_TYPES.INSTANCE_ADMIN_VERIFICATION]: "instance admin check",
      [STEP_TYPES.PASSWORD]: "password",
      [STEP_TYPES.DOCKERHUB]: "Docker Hub credentials",
      [STEP_TYPES.DISCORD]: "Discord webhooks",
    };

    return `Import user ${currentUserIndex + 1} of ${totalUsers}: ${stepNames[currentStepType] || "Unknown"}`;
  };

  const getStepIndicator = () => {
    if (!currentUser) return "";
    return `Step ${currentStepIndex + 1} of ${totalStepsForCurrentUser}: ${currentUser.username}`;
  };

  // Asked at the step that adds the user. Before the first account there is no
  // session, and the code from the server log is enough.
  const needsOwnPassword =
    Boolean(currentUser) &&
    currentStepIndex === totalStepsForCurrentUser - 1 &&
    isInstanceAdmin(currentUser) &&
    verificationStatus[currentUser.username] === true &&
    !userSkippedSteps[currentUser.username]?.has(STEP_TYPES.INSTANCE_ADMIN_VERIFICATION) &&
    Boolean(localStorage.getItem("authToken"));

  return (
    <Modal
      isOpen={isOpen}
      onClose={handleClose}
      title={getStepTitle()}
      size="md"
      isDirty={importedUsers.length < totalUsers}
      isBusy={importing || loading}
    >
      <div className={styles.form}>
        <div className={styles.stepIndicator}>
          <span>{getStepIndicator()}</span>
          <Button
            variant="secondary"
            onClick={handleSkipUser}
            disabled={importing || loading}
            title={
              totalUsers > 1
                ? "Skip this entire user and move to the next user"
                : "Skip this entire user and complete import"
            }
            size="sm"
          >
            Skip user
          </Button>
        </div>

        <div className={styles.stepWrapper}>
          <StepRenderer
            stepType={currentStepType}
            currentUser={currentUser}
            userPasswords={userPasswords}
            userPasswordConfirms={userPasswordConfirms}
            userCredentials={userCredentials}
            userStepErrors={userStepErrors}
            verificationStatus={verificationStatus}
            verifying={verifying}
            regenerating={regenerating}
            generating={generating}
            verificationTokens={verificationTokens}
            verificationInputTokens={verificationInputTokens}
            onGenerateToken={handleGenerateToken}
            onRegenerateToken={handleRegenerateToken}
            onVerifyToken={handleVerifyToken}
            onTokenChange={handleTokenChange}
            onPasswordChange={handlePasswordChange}
            onConfirmPasswordChange={handleConfirmPasswordChange}
            onDiscordCredentialUpdate={handleDiscordCredentialUpdate}
            setUsersData={setUsersData}
            currentUserIndex={currentUserIndex}
            setUserSkippedSteps={setUserSkippedSteps}
            setError={setError}
            setVerificationStatus={setVerificationStatus}
            setUserStepErrors={setUserStepErrors}
          />
          {needsOwnPassword && (
            <Input
              label="Your current password"
              type="password"
              autoComplete="current-password"
              required
              helperText="Your own, to confirm that you are adding an instance admin."
              value={ownPassword}
              onChange={(event) => setOwnPassword(event.target.value)}
            />
          )}
        </div>

        {error && (
          <Alert variant="error" className={styles.alert}>
            {error}
          </Alert>
        )}

        {/* Only show errors that occurred during import, not pre-import errors */}
        {importStarted && importErrors.length > 0 && (
          <Alert variant="warning" className={styles.alert}>
            <div>
              <strong>Not imported:</strong>
              <ul>
                {importErrors.map((err, idx) => (
                  <li key={idx}>{err}</li>
                ))}
              </ul>
            </div>
          </Alert>
        )}

        <div className={styles.actions}>
          <div className={styles.actionsLeft}>
            {(currentStepIndex > 0 || currentUserIndex > 0) && (
              <Button variant="secondary" onClick={handleBack} disabled={importing || loading}>
                Back
              </Button>
            )}
          </div>

          <div className={styles.actionsRight}>
            {[
              STEP_TYPES.DOCKERHUB,
              STEP_TYPES.DISCORD,
              STEP_TYPES.INSTANCE_ADMIN_VERIFICATION,
            ].includes(currentStepType) && (
              <Button
                variant="outline"
                onClick={handleSkip}
                disabled={importing || loading}
                className={styles.skipStepButton}
              >
                Skip step
              </Button>
            )}
            <CancelButton />
            <Button
              variant="primary"
              onClick={handleNext}
              disabled={importing || loading}
              loading={importing || loading}
            >
              {importing
                ? "Adding…"
                : currentStepIndex < totalStepsForCurrentUser - 1
                  ? "Next"
                  : currentUserIndex < totalUsers - 1
                    ? "Next user"
                    : "Finish"}
            </Button>
          </div>
        </div>
      </div>
    </Modal>
  );
}

ImportUsersModal.propTypes = {
  isOpen: PropTypes.bool.isRequired,
  onClose: PropTypes.func.isRequired,
  onSuccess: PropTypes.func.isRequired,
};

export default ImportUsersModal;
