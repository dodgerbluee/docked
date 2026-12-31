import React, { memo } from "react";
import PropTypes from "prop-types";
import { Link } from "react-router-dom";
import AvatarMenu from "./AvatarMenu";
import styles from "./Header.module.css";

/**
 * Header component for the application
 * Contains the logo and the account menu
 */
const Header = (accountMenuProps) => (
  <header className={styles.header}>
    <div className={styles.headerContent}>
      <Link to="/" className={styles.logoContainer} aria-label="Docked, go to Summary">
        <h1 className={styles.logo}>
          <img src="/img/logo.png" alt="" className={styles.logoImage} />
          <img src="/img/text-header.png" alt="Docked" className={styles.logoTextImage} />
        </h1>
      </Link>
      <div className={styles.headerActions}>
        <div className={styles.actionsContainer}>
          <AvatarMenu {...accountMenuProps} />
        </div>
      </div>
    </div>
  </header>
);

Header.propTypes = {
  username: PropTypes.string,
  name: PropTypes.string,
  userRole: PropTypes.string,
  avatar: PropTypes.string,
  darkMode: PropTypes.bool.isRequired,
  instanceAdmin: PropTypes.bool,
  version: PropTypes.string,
  onThemeToggle: PropTypes.func.isRequired,
  onLogout: PropTypes.func.isRequired,
};

export default memo(Header);
