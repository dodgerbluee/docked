import React, { useMemo } from "react";
import PropTypes from "prop-types";
import Header from "./Header/Header";
import HomePageContent from "./HomePage/components/HomePageContent";
import { BatchConfigContext } from "../contexts/BatchConfigContext";
import { computeHasUpdate } from "../utils/containerUpdateHelpers";

/**
 * HomePage Component
 * The signed-in frame: header, then the page the address asks for.
 */
function HomePage({
  version,
  batchConfig,
  batchConfigError,
  refetchBatchConfig,
  setBatchConfig,
  handleThemeToggle,
  ...pageProps
}) {
  const { username, account, avatar, darkMode, userRole, instanceAdmin, containers } = pageProps;
  const batchConfigContextValue = useMemo(
    () => ({ batchConfig, batchConfigError, refetchBatchConfig, setBatchConfig }),
    [batchConfig, batchConfigError, refetchBatchConfig, setBatchConfig]
  );

  // Memoize filtered containers - compute hasUpdate on-the-fly
  const containersWithUpdates = useMemo(
    () => containers.filter((c) => computeHasUpdate(c)),
    [containers]
  );

  return (
    <BatchConfigContext.Provider value={batchConfigContextValue}>
      <div className="App">
        <Header
          username={username}
          name={account?.name || ""}
          userRole={userRole}
          avatar={avatar}
          darkMode={darkMode}
          instanceAdmin={instanceAdmin}
          version={version}
          onThemeToggle={handleThemeToggle}
          onLogout={pageProps.handleLogoutWithCleanup}
        />
        <HomePageContent {...pageProps} containersWithUpdates={containersWithUpdates} />
      </div>
    </BatchConfigContext.Provider>
  );
}

HomePage.propTypes = {
  version: PropTypes.string,
  batchConfig: PropTypes.object.isRequired,
  batchConfigError: PropTypes.string,
  refetchBatchConfig: PropTypes.func,
  setBatchConfig: PropTypes.func.isRequired,
  handleThemeToggle: PropTypes.func.isRequired,
};

export default HomePage;
