import React, { memo, useEffect, useId, useRef, useState } from "react";
import PropTypes from "prop-types";
import { Link } from "react-router-dom";
import { Settings, Sun, Moon, LogOut, Shield } from "lucide-react";
import { TAB_NAMES } from "../../constants/apiConstants";
import { GITHUB_REPO } from "../../constants/api";
import { PAGE_PATHS } from "../../constants/routes";
import UserAvatar from "../ui/UserAvatar";
import "./AvatarMenu.css";

/**
 * AvatarMenu component
 * The account menu: who is signed in, theme, Settings, Admin, sign out and the
 * running version.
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
        aria-label="Account menu"
        aria-expanded={open}
        aria-controls={menuId}
      >
        <UserAvatar src={avatar} name={name || username} size={40} />
        <span className="avatar-identity">
          <span className="username-text">{username}</span>
          {userRole && <span className="user-role-text">{userRole}</span>}
        </span>
      </button>
      {open && (
        <div className="avatar-menu" id={menuId}>
          <div className="avatar-menu-identity">
            <div className="avatar-menu-username">{username}</div>
            {name && name !== username && <div className="avatar-menu-role">{name}</div>}
            {userRole && <div className="avatar-menu-role">{userRole}</div>}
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
          {version && (
            <a
              className="avatar-menu-version"
              href={`${GITHUB_REPO}/releases`}
              target="_blank"
              rel="noopener noreferrer"
            >
              Version {version}
            </a>
          )}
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
