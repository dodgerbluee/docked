import React from "react";
import PropTypes from "prop-types";
import { adminPath } from "../constants/routes";
import { ADMIN_TABS, ADMIN_TAB_LABELS } from "../constants/admin";
import AdvancedTab from "../components/admin/AdvancedTab";
import LogsTab from "../components/admin/LogsTab";
import SignInTab from "../components/admin/SignInTab";
import UsersTab from "../components/admin/UsersTab";
import SectionPage from "./SectionPage";

const TABS = Object.values(ADMIN_TABS).map((id) => ({
  id,
  label: ADMIN_TAB_LABELS[id],
  path: adminPath(id),
}));

/** What only an instance admin can see and change. */
export default function AdminPage({ account }) {
  const tabs = {
    [ADMIN_TABS.USERS]: () => <UsersTab accountId={account?.id} />,
    [ADMIN_TABS.SIGN_IN]: () => <SignInTab />,
    [ADMIN_TABS.LOGS]: () => <LogsTab />,
    [ADMIN_TABS.ADVANCED]: () => <AdvancedTab />,
  };
  return (
    <SectionPage title="Admin" tabs={TABS}>
      {(tab) => tabs[tab]()}
    </SectionPage>
  );
}

AdminPage.propTypes = { account: PropTypes.object };
