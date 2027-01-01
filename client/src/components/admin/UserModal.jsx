import React, { useEffect, useState } from "react";
import PropTypes from "prop-types";
import { graphqlClient } from "../../graphql/client";
import {
  CREATE_USER_MUTATION,
  DELETE_USER_MUTATION,
  DISCONNECT_USER_SSO_MUTATION,
  UPDATE_USER_MUTATION,
  USER_STATS_QUERY,
} from "../../graphql/queries";
import { useFormValues } from "../../hooks/useFormValues";
import { formatDate } from "../../utils/batchFormatters";
import { toast } from "../../utils/toast";
import { PASSWORD_HINT, validatePassword, validateUsername } from "../../utils/validation";
import Checkbox from "../ui/Checkbox";
import ConnectionsTable from "../ui/ConnectionsTable";
import ConfirmDialog from "../ui/ConfirmDialog";
import FormModal from "../ui/FormModal";
import Input from "../ui/Input";
import Select from "../ui/Select";
import { SettingRow, SettingRows } from "../ui/Settings";
import styles from "./UserModal.module.css";

const ROLES = [
  { value: "MEMBER", label: "Member" },
  { value: "ADMINISTRATOR", label: "Administrator" },
];

/** Add a user, or change one. Whatever ends their sessions says so. */
export default function UserModal({ user, isYou, onSaved, onClose }) {
  const [repos, setRepos] = useState(null);
  const [deleting, setDeleting] = useState(false);
  const [connections, setConnections] = useState(user?.ssoConnections || []);
  const [disconnecting, setDisconnecting] = useState(null);
  const [typedName, setTypedName] = useState("");
  const { values, setValue, bind, isDirty } = useFormValues({
    username: user?.username || "",
    name: user?.name || "",
    email: user?.email || "",
    password: "",
    currentPassword: "",
    role: user?.role || "MEMBER",
    instanceAdmin: Boolean(user?.instanceAdmin),
    disabled: Boolean(user?.disabled),
  });

  // The server asks for it too: a session alone must not make an admin or set
  // someone's password.
  const needsOwnPassword =
    (values.instanceAdmin && !user?.instanceAdmin) || Boolean(user && values.password);

  useEffect(() => {
    if (!user) return undefined;
    let current = true;
    graphqlClient
      .query(USER_STATS_QUERY, { id: String(user.id) })
      .toPromise()
      .then(({ data }) => current && setRepos(data?.user?.trackedAppCount ?? null));
    return () => {
      current = false;
    };
  }, [user]);

  const save = async () => {
    const username = values.username.trim();
    const problem =
      (username !== user?.username && validateUsername(username)) ||
      ((!user || values.password) && validatePassword(values.password));
    if (problem) throw new Error(problem);

    const input = {
      username,
      name: values.name.trim(),
      email: values.email.trim(),
      role: values.role,
      instanceAdmin: values.instanceAdmin,
      ...(values.password && { password: values.password }),
      ...(user && { disabled: values.disabled }),
      ...(needsOwnPassword && { currentPassword: values.currentPassword }),
    };
    const { data, error } = await graphqlClient
      .mutation(
        user ? UPDATE_USER_MUTATION : CREATE_USER_MUTATION,
        user ? { id: String(user.id), input } : { input }
      )
      .toPromise();
    if (error || !(data?.updateUser || data?.createUser)) {
      throw new Error(
        error?.graphQLErrors?.[0]?.message || error?.message || "The user could not be saved."
      );
    }
    toast.success(user ? "User saved." : `${username} added.`);
    onSaved();
  };

  const remove = async () => {
    const { data, error } = await graphqlClient
      .mutation(DELETE_USER_MUTATION, { userId: String(user.id) })
      .toPromise();
    if (error || !data?.deleteUser?.success) {
      throw new Error(error?.message || data?.deleteUser?.message || "The user was not deleted.");
    }
    toast.success(`${user.username} deleted.`);
    onSaved();
    onClose();
  };

  const disconnect = async () => {
    const { data, error } = await graphqlClient
      .mutation(DISCONNECT_USER_SSO_MUTATION, {
        userId: String(user.id),
        provider: disconnecting.provider,
      })
      .toPromise();
    if (error || !data?.disconnectUserSSO?.success) {
      throw new Error(
        error?.graphQLErrors?.[0]?.message || error?.message || "It could not be disconnected."
      );
    }
    setConnections((all) => all.filter((c) => c.provider !== disconnecting.provider));
    toast.success(`${disconnecting.displayName} is disconnected for ${user.username}.`);
    onSaved();
  };

  return (
    <>
      <FormModal
        title={user ? `Edit ${user.name || user.username}` : "Add user"}
        description={
          user &&
          [
            `Added ${formatDate(user.createdAt)}`,
            repos !== null && `follows ${repos} repo${repos === 1 ? "" : "s"}`,
          ]
            .filter(Boolean)
            .join(", ") + "."
        }
        isDirty={isDirty}
        onClose={onClose}
        onSubmit={save}
        submitLabel={user ? "Save" : "Add user"}
        deleteLabel="Delete user"
        onDelete={user && !isYou ? () => setDeleting(true) : undefined}
      >
        <Input label="Username" autoComplete="off" required {...bind("username")} />
        <Input label="Name" autoComplete="off" {...bind("name")} />
        <Input label="Email" type="email" autoComplete="off" {...bind("email")} />
        <Input
          label={user ? "New password" : "Password"}
          type="password"
          autoComplete="new-password"
          required={!user}
          helperText={
            user
              ? `Leave blank to keep the current one. ${PASSWORD_HINT} A new one signs them out everywhere.`
              : PASSWORD_HINT
          }
          {...bind("password")}
        />
        {user && !isYou && connections.length > 0 && (
          <div className={styles.row}>
            <SettingRows>
              <SettingRow
                title="Single sign-on"
                detail={
                  user.hasPassword
                    ? "They can also sign in with their password"
                    : "Set a password first, or they can’t get in"
                }
              />
              <ConnectionsTable
                connections={connections}
                disabled={!user.hasPassword}
                onDisconnect={setDisconnecting}
              />
            </SettingRows>
          </div>
        )}
        <Select label="Role" options={ROLES} {...bind("role")} />
        <Checkbox
          label="Instance admin"
          helperText="Sees Admin: users, sign-in and the server log."
          checked={values.instanceAdmin}
          onChange={(checked) => setValue("instanceAdmin", checked)}
        />
        {user && !isYou && (
          <Checkbox
            label="Disabled"
            helperText="Cannot sign in. Nothing of theirs is deleted."
            checked={values.disabled}
            onChange={(checked) => setValue("disabled", checked)}
          />
        )}
        {needsOwnPassword && (
          <Input
            label="Your current password"
            type="password"
            autoComplete="current-password"
            required
            helperText="Your own, to confirm that this change comes from you."
            {...bind("currentPassword")}
          />
        )}
      </FormModal>
      {user && (
        <ConfirmDialog
          isOpen={Boolean(disconnecting)}
          onClose={() => setDisconnecting(null)}
          onConfirm={disconnect}
          title={`Disconnect ${disconnecting?.displayName} for ${user.name || user.username}?`}
          message="They are signed out and sign in with their password. They can connect again with that password. To keep someone out, disable the account instead."
          confirmText="Disconnect"
          busyText="Disconnecting…"
        />
      )}
      {user && (
        <ConfirmDialog
          isOpen={deleting}
          onClose={() => {
            setDeleting(false);
            setTypedName("");
          }}
          onConfirm={remove}
          title={`Delete ${user.username}?`}
          message="Their sources, repos, tokens, webhooks and history are deleted for good. To only keep them out, disable the account instead."
          confirmText="Delete user"
          busyText="Deleting…"
          confirmDisabled={typedName !== user.username}
        >
          <Input
            label={`Type ${user.username} to confirm`}
            autoComplete="off"
            value={typedName}
            onChange={(event) => setTypedName(event.target.value)}
          />
        </ConfirmDialog>
      )}
    </>
  );
}

UserModal.propTypes = {
  user: PropTypes.object,
  isYou: PropTypes.bool,
  onSaved: PropTypes.func.isRequired,
  onClose: PropTypes.func.isRequired,
};
