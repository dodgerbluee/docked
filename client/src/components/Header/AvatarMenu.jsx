import React, { memo, useEffect, useId, useRef, useState } from "react";
import PropTypes from "prop-types";
import { Link } from "react-router-dom";
import { Settings, Sun, Moon, LogOut, Shield } from "lucide-react";
import { TAB_NAMES } from "../../constants/apiConstants";
import { GITHUB_REPO } from "../../constants/api";
import { PAGE_PATHS } from "../../constants/routes";
import UserAvatar from "../ui/UserAvatar";
import "./AvatarMenu.css";

/** Lucide has no GitHub icon any more, so this row draws both of its own. */
const OutlineIcon = ({ size, children }) => (
  <svg
    width={size}
    height={size}
    viewBox="0 0 24 24"
    fill="none"
    stroke="currentColor"
    strokeWidth={2}
    strokeLinecap="round"
    strokeLinejoin="round"
    aria-hidden="true"
  >
    {children}
  </svg>
);

OutlineIcon.propTypes = {
  size: PropTypes.number.isRequired,
  children: PropTypes.node.isRequired,
};

/**
 * AvatarMenu component
 * The account menu: who is signed in, theme, Settings, Admin, sign out, the
 * repository and the running version.
 */
const AvatarMenu = ({
  username,
  name,
  userRole,
  avatar,
  darkMode,
  instanceAdmin,
  version,
  onThemeToggle,
  onLogout,
}) => {
  const [open, setOpen] = useState(false);
  const containerRef = useRef(null);
  const buttonRef = useRef(null);
  const menuId = useId();
  const close = () => setOpen(false);

  useEffect(() => {
    if (!open) return undefined;
    const onPointerDown = (event) => {
      if (!containerRef.current?.contains(event.target)) setOpen(false);
    };
    const onKeyDown = (event) => {
      if (event.key !== "Escape") return;
      setOpen(false);
      buttonRef.current?.focus();
    };
    document.addEventListener("mousedown", onPointerDown);
    document.addEventListener("keydown", onKeyDown);
    return () => {
      document.removeEventListener("mousedown", onPointerDown);
      document.removeEventListener("keydown", onKeyDown);
    };
  }, [open]);

  return (
    <div className="avatar-menu-container" ref={containerRef}>
      <button
        ref={buttonRef}
        type="button"
        className="avatar-button"
        onClick={() => setOpen((shown) => !shown)}
        aria-expanded={open}
        aria-controls={menuId}
      >
        <UserAvatar src={avatar} name={name || username} size={40} />
        <span className="avatar-identity">
          <span className="username-text">{username}</span>
          {userRole && <span className="user-role-text">{userRole}</span>}
        </span>
        <span className="sr-only"> Account menu</span>
      </button>
      {open && (
        <div className="avatar-menu" id={menuId}>
          <div className="avatar-menu-identity">
            <div className="avatar-menu-username">{username}</div>
          </div>
          <button type="button" className="avatar-menu-item" onClick={onThemeToggle}>
            {darkMode ? <Sun size={16} /> : <Moon size={16} />}
            {darkMode ? "Light mode" : "Dark mode"}
          </button>
          <Link className="avatar-menu-item" to={PAGE_PATHS[TAB_NAMES.SETTINGS]} onClick={close}>
            <Settings size={16} />
            Settings
          </Link>
          {instanceAdmin && (
            <Link className="avatar-menu-item" to={PAGE_PATHS[TAB_NAMES.ADMIN]} onClick={close}>
              <Shield size={16} />
              Admin
            </Link>
          )}
          <div className="avatar-menu-divider" />
          <button
            type="button"
            className="avatar-menu-item"
            onClick={() => {
              close();
              onLogout();
            }}
          >
            <LogOut size={16} />
            Sign out
          </button>
          <div className="avatar-menu-version">
            <a
              className="avatar-menu-item"
              href={GITHUB_REPO}
              target="_blank"
              rel="noopener noreferrer"
              aria-label="Docked on GitHub"
            >
              <OutlineIcon size={16}>
                <path
                  transform="translate(1 1) scale(.92)"
                  d="M15 22v-4a3.5 3.5 0 0 0-1-2.7c3.3-.4 6.7-1.6 6.7-7.3a5.7 5.7 0 0 0-1.5-4c.1-.4.7-1.8-.2-3.7 0 0-1.3-.4-4.2 1.5a14.6 14.6 0 0 0-7.6 0C4.3-.1 3 .3 3 .3 2.1 2.2 2.7 3.6 2.8 4a5.7 5.7 0 0 0-1.5 4c0 5.7 3.4 6.9 6.7 7.3A3.5 3.5 0 0 0 7 18v4m0-3c-3 .9-4-1.5-5-2"
                />
              </OutlineIcon>
              GitHub
            </a>
            {version && (
              <a
                className="avatar-menu-item avatar-menu-release"
                href={`${GITHUB_REPO}/releases`}
                target="_blank"
                rel="noopener noreferrer"
                aria-label={`Version ${version}, release notes`}
              >
                {version}
                <OutlineIcon size={14}>
                  <path d="M20 13 13 20a2 2 0 0 1-2.8 0L3 12.8V4a1 1 0 0 1 1-1h8.8L20 10.2a2 2 0 0 1 0 2.8ZM7.5 7.5h.01" />
                </OutlineIcon>
              </a>
            )}
          </div>
        </div>
      )}
    </div>
  );
};

AvatarMenu.propTypes = {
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

export default memo(AvatarMenu);
