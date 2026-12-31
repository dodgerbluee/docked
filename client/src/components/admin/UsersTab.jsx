import React, { useCallback, useEffect, useState } from "react";
import PropTypes from "prop-types";
import { graphqlClient } from "../../graphql/client";
import { USERS_QUERY } from "../../graphql/queries";
import { useExport } from "../../hooks/useExport";
import { useUserAvatar } from "../../hooks/useUserAvatar";
import { formatDate } from "../../utils/batchFormatters";
import ImportUsersModal from "../ImportUsersModal";
import Alert from "../ui/Alert";
import Button from "../ui/Button";
import LoadError from "../ui/LoadError";
import LoadingSpinner from "../ui/LoadingSpinner";
import { SettingRow, SettingRows, SettingSection } from "../ui/Settings";
import StatusBadge from "../ui/StatusBadge";
import UserAvatar from "../ui/UserAvatar";
import UserModal from "./UserModal";
import styles from "./UsersTab.module.css";

const roleLabel = (user) => (user.role === "ADMINISTRATOR" ? "Administrator" : "Member");

function UserRow({ user, isYou, onOpen }) {
  const avatar = useUserAvatar(user.id);
  return (
    <li>
      <button type="button" className={styles.user} onClick={onOpen}>
        <UserAvatar src={avatar} name={user.name || user.username} />
        <span className={styles.who}>
          <span className={styles.name}>
            {user.name || user.username}
            {isYou && " (you)"}
          </span>
          <span className={styles.detail}>
            {user.username} ·{" "}
            {user.lastLogin ? `Last signed in ${formatDate(user.lastLogin)}` : "Never signed in"}
          </span>
        </span>
        <span className={styles.badges}>
          <StatusBadge>{roleLabel(user)}</StatusBadge>
          {user.instanceAdmin && <StatusBadge tone="good">Instance admin</StatusBadge>}
          {user.disabled && <StatusBadge tone="bad">Disabled</StatusBadge>}
        </span>
      </button>
    </li>
  );
}

UserRow.propTypes = {
  user: PropTypes.object.isRequired,
  isYou: PropTypes.bool,
  onOpen: PropTypes.func.isRequired,
};

/** Everyone with an account. A row opens that account. */
export default function UsersTab({ accountId }) {
  const [users, setUsers] = useState(null);
  const [error, setError] = useState("");
  const [open, setOpen] = useState(null); // {} adds, a user edits
  const [importing, setImporting] = useState(false);
  const { exporting, exportError, handleExport } = useExport();

  const load = useCallback(async () => {
    const { data, error: failure } = await graphqlClient.query(USERS_QUERY).toPromise();
    setError(failure?.message || "");
    if (data?.users) setUsers(data.users);
  }, []);

  useEffect(() => {
    load();
  }, [load]);

  return (
    <>
      <SettingSection
        title="Users"
        action={
          <Button size="sm" onClick={() => setOpen({})}>
            Add user
          </Button>
        }
      >
        {error && <LoadError onRetry={load}>The users could not be loaded: {error}</LoadError>}
        {!users && !error && <LoadingSpinner size="md" message="Loading users…" />}
        {users && (
          <ul className={styles.users}>
            {users.map((user) => (
              <UserRow
                key={user.id}
                user={user}
                isYou={String(user.id) === String(accountId)}
                onOpen={() => setOpen(user)}
              />
            ))}
          </ul>
        )}
      </SettingSection>

      <SettingSection title="Move users">
        {exportError && <Alert variant="error">{exportError}</Alert>}
        <SettingRows>
          <SettingRow title="Import users" detail="Adds accounts from a Docked user export.">
            <Button variant="outline" size="sm" onClick={() => setImporting(true)}>
              Import users
            </Button>
          </SettingRow>
          <SettingRow
            title="Export users"
            detail="A JSON file with every account. Keep it safe: it names your users."
          >
            <Button
              variant="outline"
              size="sm"
              disabled={exporting}
              onClick={() => handleExport("/api/auth/export-users", "docked-users-export")}
            >
              {exporting ? "Exporting…" : "Export users"}
            </Button>
          </SettingRow>
        </SettingRows>
      </SettingSection>

      {open && (
        <UserModal
          user={open.id ? open : null}
          isYou={Boolean(open.id) && String(open.id) === String(accountId)}
          onSaved={load}
          onClose={() => setOpen(null)}
        />
      )}
      <ImportUsersModal
        isOpen={importing}
        onClose={() => setImporting(false)}
        onSuccess={() => {
          setImporting(false);
          load();
        }}
      />
    </>
  );
}

UsersTab.propTypes = { accountId: PropTypes.oneOfType([PropTypes.string, PropTypes.number]) };
