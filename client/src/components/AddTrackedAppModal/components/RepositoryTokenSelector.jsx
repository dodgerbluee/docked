/**
 * Repository Token Selector Component
 * Allows selecting an existing token or adding a new one
 */

import React, { useState, useEffect, useMemo, useCallback, useId } from "react";
import PropTypes from "prop-types";
import { Plus } from "lucide-react";
import Select from "react-select";
import { useRepositoryAccessTokens } from "../../../hooks/useRepositoryAccessTokens";
import RegistryTokenModal from "../../settings/integrations/RegistryTokenModal";
import { getProviderIcon, getProviderLabel } from "../../../utils/providerHelpers";
import Button from "../../ui/Button";
import { selectStyles } from "../utils/selectStyles";
import styles from "./RepositoryTokenSelector.module.css";

const RepositoryTokenSelector = React.memo(function RepositoryTokenSelector({
  provider,
  selectedTokenId,
  onTokenChange,
  loading,
}) {
  const inputId = useId();
  const [showAddModal, setShowAddModal] = useState(false);
  const {
    tokens,
    loading: tokensLoading,
    createOrUpdateToken,
    fetchTokens,
  } = useRepositoryAccessTokens();

  // Filter tokens by provider
  const providerTokens = useMemo(
    () => tokens.filter((token) => token.provider === provider),
    [tokens, provider]
  );

  useEffect(() => {
    if (provider) {
      fetchTokens();
    }
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [provider]);

  const handleAddToken = useCallback(
    async (tokenProvider, accessToken) => {
      const result = await createOrUpdateToken(tokenProvider, accessToken);
      if (!result?.success) throw new Error(result?.error || "The token could not be saved.");
      await fetchTokens();
      if (result.id) onTokenChange(result.id);
    },
    [createOrUpdateToken, fetchTokens, onTokenChange]
  );

  // Create options for the dropdown, including "None" option
  const tokenOptions = useMemo(() => {
    const options = [
      {
        value: null,
        label: "None",
        isDisabled: false,
      },
    ];

    providerTokens.forEach((token) => {
      const IconComponent = getProviderIcon(token.provider);
      options.push({
        value: token.id,
        label: token.name || `${getProviderLabel(token.provider)} token`,
        icon: IconComponent,
        hasToken: token.has_token,
      });
    });

    return options;
  }, [providerTokens]);

  const selectedOption = useMemo(
    () => tokenOptions.find((opt) => opt.value === selectedTokenId) || tokenOptions[0],
    [tokenOptions, selectedTokenId]
  );

  const formatOptionLabel = useCallback(
    ({ label, icon: IconComponent, hasToken }) => (
      <div className={styles.optionLabel}>
        {IconComponent && (
          <span className={styles.optionIcon}>
            <IconComponent size={16} />
          </span>
        )}
        <span>{label}</span>
        {hasToken === false && <span className={styles.notConfigured}>(not configured)</span>}
      </div>
    ),
    []
  );

  const handleTokenChange = useCallback(
    (option) => {
      onTokenChange(option.value);
    },
    [onTokenChange]
  );

  const handleModalClose = useCallback(() => {
    setShowAddModal(false);
  }, []);

  const handleModalOpen = useCallback(() => {
    setShowAddModal(true);
  }, []);

  return (
    <div className={styles.tokenSelector}>
      <label htmlFor={inputId} className={styles.label}>
        {getProviderLabel(provider)} access token (optional)
      </label>
      <div className={styles.tokenSelectWrapper}>
        <Select
          inputId={inputId}
          value={selectedOption}
          onChange={handleTokenChange}
          options={tokenOptions}
          formatOptionLabel={formatOptionLabel}
          placeholder="Choose a token…"
          isSearchable={false}
          isDisabled={loading || tokensLoading}
          styles={selectStyles}
          classNamePrefix="react-select"
        />
        <Button
          type="button"
          variant="outline"
          size="sm"
          onClick={handleModalOpen}
          disabled={loading || tokensLoading}
          icon={Plus}
          className={styles.addTokenButton}
        >
          {providerTokens.length > 0 ? "Replace token" : "Add token"}
        </Button>
      </div>
      <small className={styles.helperText}>Needed for private repositories.</small>

      {showAddModal && (
        <RegistryTokenModal
          available={[provider]}
          existing={providerTokens[0]}
          onSave={handleAddToken}
          onClose={handleModalClose}
        />
      )}
    </div>
  );
});

RepositoryTokenSelector.propTypes = {
  provider: PropTypes.oneOf(["github", "gitlab"]).isRequired,
  selectedTokenId: PropTypes.number,
  onTokenChange: PropTypes.func.isRequired,
  loading: PropTypes.bool,
};

export default RepositoryTokenSelector;
